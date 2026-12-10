// Package gitread reads a worktree's state from git, read-only: its branch,
// how many paths are dirty and how many commits are not pushed, which is
// what R3 asks of a stop and what the view's needs-you shows. It is one of
// the places R8 lets run a program, and its status runs through gitrun,
// which refuses a filter the repository defines and writes no index.
package gitread

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// State is one worktree's: spec.Worktree, under the name this package has
// always given it.
type State = spec.Worktree

// MaxPaths is the most dirty paths kept: a refusal names a few, and counts
// the rest.
const MaxPaths = 10

// DefaultTimeout bounds one of the short reads (remote.go's), and Quick is
// the bound a caller that must answer fast puts on a status read through its
// context: the view and a hook, which a stalled disk must not hang.
const (
	DefaultTimeout = 3 * time.Second
	Quick          = 3 * time.Second
)

// DefaultStatusTimeout is how long one git status may take before it is
// tried again, once, and then unread: 3 seconds was too short for a
// worktree on a machine at load 18, and R3 refused stops and idle sleeps
// over trees it only could not read in time. machine.toml's
// [git] status_timeout sets it. It was 15 s; gitrun ends any run past 10
// seconds, so it is MaxStatusTimeout, the longest a read can take.
const DefaultStatusTimeout = MaxStatusTimeout

// statusTimeout is what SetStatusTimeout set, 0 for the default.
var statusTimeout atomic.Int64

// SetStatusTimeout sets how long one git status may take; d <= 0 is the
// default.
func SetStatusTimeout(d time.Duration) { statusTimeout.Store(int64(max(d, 0))) }

// StatusTimeout is how long one git status may take now.
func StatusTimeout() time.Duration {
	if d := time.Duration(statusTimeout.Load()); d > 0 {
		return d
	}
	return DefaultStatusTimeout
}

// Read is dir's state, read through gitrun (readStatus): the branch, the
// commits on it that no remote branch holds (notOnRemote, where git's count
// against the upstream is not 0) and the dirty paths, or an error naming a
// filter the worktree's configuration defines, never a clean tree. A status
// that runs past StatusTimeout (at most MaxStatusTimeout) is tried once more
// before the tree is unread; a deadline the caller set is its own, and not
// tried again.
func Read(ctx context.Context, dir string) (State, error) {
	if st, err := os.Stat(dir); err != nil {
		return State{}, err
	} else if !st.IsDir() {
		return State{}, fmt.Errorf("%s is not a folder", dir)
	}
	limit := min(StatusTimeout(), MaxStatusTimeout)
	st, err := statusOnce(ctx, dir, limit)
	if errors.Is(err, gitrun.ErrDeadline) && ctx.Err() == nil {
		st, err = statusOnce(ctx, dir, limit)
		if errors.Is(err, gitrun.ErrDeadline) {
			err = fmt.Errorf("git status did not answer within %s, twice: the worktree is slow to read", limit)
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return State{}, fmt.Errorf("git status: %w", ctx.Err())
		}
		return State{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if st.Unpushed == nil || *st.Unpushed > 0 {
		notOnRemote(ctx, dir, &st)
	}
	return st, nil
}

// statusOnce is one status read of dir within limit; a test puts a slow one
// in its place.
var statusOnce = func(ctx context.Context, dir string, limit time.Duration) (State, error) { //nolint:gochecknoglobals // test seam: a test puts a slow read in its place
	g, err := statusGit(limit)
	if err != nil {
		return State{}, err
	}
	return readStatus(ctx, g, dir)
}

// Status is spec.Git's reading of the worktree at dir: Read's state as the
// slot names it. A tree Read could not read is the error and no count.
func (DefaultBranch) Status(ctx context.Context, dir string) (spec.Worktree, error) {
	return Read(ctx, dir)
}

// NoRemote is spec.Git's Outgoing.
func (DefaultBranch) NoRemote(ctx context.Context, dir string) ([]string, error) {
	return Outgoing(ctx, dir)
}

// Origin is dir's origin as owner/name (Remote), for the caller that holds a DefaultBranch.
func (DefaultBranch) Origin(ctx context.Context, dir string) (string, error) {
	return Remote(ctx, dir)
}

// noUpstream and detached are what readStatus says of a branch with no upstream
// and of a detached HEAD, which an e2e agent checking out what it tests
// leaves; both are counted against the remote branches.
const (
	noUpstream = "the branch has no upstream, so what is unpushed is not known"
	detached   = "a detached HEAD has no upstream to be ahead of"
)

// notOnRemote counts the commits on HEAD that no remote-tracking branch
// holds: what a push would still have to carry. Read asks it of every
// branch git does not already count as pushed, since a commit any remote
// branch holds is pushed (R3), whatever the upstream is. A worktree setup
// made with `git worktree add -b skein/<agent>` has no upstream until its
// first `git push -u`; one made from origin/main tracks origin/main, and a
// push to origin/<branch> without -u leaves it ahead of that; an upstream
// deleted after a merge is gone. Each read as unpushed or "not known", and
// R3 refused the stand-down of work that was on the remote. Remote refs
// that are stale only count more commits as unpushed, never fewer. A count
// that can't be read leaves the state as it was: git's own count, or not
// known.
func notOnRemote(ctx context.Context, dir string, st *State) {
	out, err := read(ctx, ShortTimeout(), dir, "rev-list", "--count", "HEAD", "--not", "--remotes")
	if err != nil {
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return
	}
	st.Unpushed, st.Why = &n, ""
}

// A Found is what is at a folder an agent may work in.
type Found int

// What may be there: nothing, a file, a folder that is no git checkout, a
// clone of its own, a worktree of the main clone asked about, and a
// worktree of another.
const (
	Missing Found = iota
	File
	Folder
	Clone
	WorktreeOfMain
	WorktreeElse
)

// Look is what is at dir, read from the disk and its .git, running no git:
// a linked worktree's .git is a file naming its folder under the main
// clone's .git/worktrees. err is a path that could not be read; a missing
// one is not an error.
func Look(main, dir string) (Found, error) {
	st, err := os.Stat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return Missing, nil
	case err != nil:
		return Missing, err
	case !st.IsDir():
		return File, nil
	}
	dot := filepath.Join(dir, ".git")
	st, err = os.Lstat(dot)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return Folder, nil
	case err != nil:
		return Missing, err
	case st.IsDir():
		return Clone, nil
	}
	switch IsWorktreeOf(main, dir) {
	case spec.Yes:
		return WorktreeOfMain, nil
	case spec.No:
		return WorktreeElse, nil
	}
	return Missing, fmt.Errorf("could not read %s", dot)
}

// IsWorktreeOf is whether dir is a linked worktree of the main clone at
// main, by the gitdir its .git file names, with symlinks resolved.
func IsWorktreeOf(main, dir string) spec.Tri {
	b, err := os.ReadFile(filepath.Join(dir, ".git")) //nolint:gosec // a worktree's own pointer file
	if err != nil {
		return spec.Unread
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
	if !ok {
		return spec.No
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	under, err := filepath.EvalSymlinks(filepath.Join(main, ".git", "worktrees"))
	if err != nil {
		return spec.No
	}
	if r, err := filepath.EvalSymlinks(gitdir); err == nil {
		gitdir = r
	}
	if rel, err := filepath.Rel(under, gitdir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		return spec.Yes
	}
	return spec.No
}
