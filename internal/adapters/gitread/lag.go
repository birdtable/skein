package gitread

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/dustin/go-humanize/english"
)

// ErrNotARepo is a folder with no git repository in it or above it.
var ErrNotARepo = errors.New("not in a git working tree")

// ErrNoDefault is a clone whose origin sets no default branch (origin/HEAD).
var ErrNoDefault = errors.New("its origin sets no default branch")

// A Lag is how a clone's checkout stands against its origin's default
// branch, as last fetched: read so a roster clone that fell behind
// what people pushed to it is caught up, or named.
type Lag struct {
	// Default is origin's default branch, "main" for origin/HEAD at
	// origin/main, and Branch the one the checkout has, "" when detached.
	Default, Branch string
	// Behind and Ahead are the commits origin/HEAD has that HEAD has not,
	// and the other way.
	Behind, Ahead int
	// Commits are the ones it is behind, newest first, "<short> <subject>".
	Commits []string
	// Dirty are the tracked paths the checkout has changed, in the way of a
	// fast-forward or not. Untracked files are not among them.
	Dirty []string
	// Edited are those of Dirty the incoming commits change too, and
	// Untracked what no commit holds, an ignored file among it, where they
	// add a path: what a fast-forward waits on (InWay).
	Edited, Untracked []string
	// Shallow is a shallow clone, where Edited is all of Dirty.
	Shallow bool
	// Merging is an index with paths of a merge not yet finished.
	Merging bool
}

// FastForward is whether the checkout can move to origin/HEAD with
// nothing of its own lost: behind, on the default branch, with nothing
// committed origin lacks, no merge of its own unfinished and nothing the
// incoming commits write over. A change they do not touch stays as it is.
func (l Lag) FastForward() bool {
	return l.Behind > 0 && l.Ahead == 0 && !l.Merging && len(l.InWay()) == 0 && l.Branch != "" && l.Branch == l.Default
}

// Diverged is a checkout behind origin with commits of its own.
func (l Lag) Diverged() bool { return l.Behind > 0 && l.Ahead > 0 }

// Why is why a checkout that is behind does not fast-forward, "" when it
// can or is not behind: commits of its own, then Obstacles.
func (l Lag) Why() string {
	if l.Behind == 0 || l.FastForward() {
		return ""
	}
	var why []string
	if l.Ahead > 0 {
		why = append(why, fmt.Sprintf("it has diverged from origin/%s, with %d commit%s of its own", l.Default, l.Ahead, english.PluralWord(l.Ahead, "", "s")))
	}
	return strings.Join(append(why, l.Obstacles()...), ", and ")
}

// Obstacles are what keeps a checkout from fast-forwarding besides
// commits of its own: another branch or a detached HEAD, a merge not
// finished, and what the incoming commits write over; for a diverged one,
// every tracked path it has changed.
func (l Lag) Obstacles() []string {
	var why []string
	switch {
	case l.Branch == "":
		why = append(why, "its HEAD is detached")
	case l.Branch != l.Default:
		why = append(why, fmt.Sprintf("it has %s checked out, not %s", l.Branch, l.Default))
	}
	if l.Merging {
		why = append(why, "a merge of its own is not finished")
	}
	return append(why, l.waits()...)
}

// Toplevel is the folder of the working tree dir is in: the clone, or the
// linked worktree, a file in dir belongs to. ErrNotARepo is a folder with no
// repository there or above; any other error is a failed reading, one of a
// repository git would not read among them (holdsNone).
func Toplevel(ctx context.Context, dir string) (string, error) {
	top, err := topLevel(ctx, dir)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		top, err = topLevel(ctx, dir) // a read, tried once more as read tries one
	}
	if nr, ok := errors.AsType[*gitrun.NotReady](err); ok && nr.Reason == gitrun.NoRepository {
		if herr := holdsNone(folder(dir)); herr != nil {
			return "", fmt.Errorf("%w: %w", herr, err)
		}
		return "", fmt.Errorf("%s: %w", dir, ErrNotARepo)
	}
	return top, err
}

// What a folder holds that is a repository's top, and what a bare one holds
// beside its objects and refs.
const (
	dotGit   = ".git"
	headFile = "HEAD"
)

// holdsNone is nil where neither dir nor a folder above it holds a .git or a
// bare repository's files, and otherwise what is there or could not be
// looked at. gitrun's NoRepository is also a bare repository, another user's
// and one of a format git does not know, and none of those is no repository
// (R3).
func holdsNone(dir string) error {
	d, err := filepath.EvalSymlinks(dir) // git looks up from the folder itself, not from a link to it
	if err != nil {
		return err
	}
	for {
		for _, layout := range [][]string{{dotGit}, {headFile, "objects", "refs"}} {
			held := true
			for _, name := range layout {
				_, err := os.Lstat(filepath.Join(d, name))
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
				held = held && err == nil
			}
			if held {
				return fmt.Errorf("%s holds a repository git did not read", d)
			}
		}
		if filepath.Dir(d) == d {
			return nil
		}
		d = filepath.Dir(d)
	}
}

// topLevel is gitrun's TopLevel of dir under the short limit: the top in
// this system's own form, whatever separator git printed it with.
func topLevel(ctx context.Context, dir string) (string, error) {
	return within(ctx, ShortTimeout(), "top-level", func(ctx context.Context, g *gitrun.Git) (string, error) {
		return g.TopLevel(ctx, folder(dir))
	})
}

// gitPath is a path as git printed it, in this system's own form: git prints
// a Windows path with forward slashes, which gitrun refuses as not clean.
// It stays for the answers gitrun has no reader of: the git dir, the common
// dir and the lock a failed fetch names. The work tree's top is TopLevel's.
func gitPath(out []byte) string {
	return filepath.FromSlash(strings.TrimSpace(string(out)))
}

// GitDir is the absolute folder of dir's own git files: where its
// index.lock is, for a worktree its own folder under the common one.
func GitDir(ctx context.Context, dir string) (string, error) {
	out, err := read(ctx, ShortTimeout(), dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	return gitPath(out), nil
}

// LagOf reads clone's Lag against origin/HEAD as last fetched: it fetches
// nothing and changes nothing. ErrNoDefault is a clone whose origin sets no
// default branch, which has nothing to be behind; any other error is a
// reading that failed.
func LagOf(ctx context.Context, clone string) (Lag, error) {
	limit := ShortTimeout()
	def, ok := defaultBranchName(ctx, limit, clone)
	if !ok {
		// no origin/HEAD, or no repository to have one: git says which
		if _, err := read(ctx, limit, clone, "rev-parse", "--absolute-git-dir"); err != nil {
			return Lag{}, err
		}
		return Lag{}, fmt.Errorf("%s: %w", clone, ErrNoDefault)
	}
	l := Lag{Default: def}
	if out, err := read(ctx, limit, clone, "rev-parse", "--symbolic-full-name", "HEAD"); err == nil {
		// refs/heads/<name> for a branch; HEAD, a detached one, names none
		l.Branch = strings.TrimPrefix(strings.TrimSpace(string(out)), "refs/heads/")
		if l.Branch == "HEAD" {
			l.Branch = ""
		}
	}
	out, err := read(ctx, limit, clone, "rev-list", "--left-right", "--count", "HEAD..."+DefaultRef)
	if err != nil {
		return Lag{}, err
	}
	counts := strings.Fields(string(out))
	if len(counts) != 2 {
		return Lag{}, fmt.Errorf("git rev-list --count answered %q", strings.TrimSpace(string(out)))
	}
	if l.Ahead, err = strconv.Atoi(counts[0]); err != nil {
		return Lag{}, err
	}
	if l.Behind, err = strconv.Atoi(counts[1]); err != nil {
		return Lag{}, err
	}
	if l.Behind > 0 {
		if out, err = read(ctx, limit, clone, "rev-list", "--no-commit-header", "--format=%h %s", "HEAD.."+DefaultRef); err != nil {
			return Lag{}, err
		}
		l.Commits = lines(out)
	}
	// The tracked paths that differ, through gitrun: Status refuses a
	// filter the clone's configuration defines before git status runs it.
	g, err := statusGit(limit)
	if err != nil {
		return Lag{}, err
	}
	st, err := g.Status(ctx, clone)
	if err != nil {
		return Lag{}, statusErr(err)
	}
	if st.Staged+st.Changed+st.Unmerged > 0 {
		if l.Dirty, err = dirtyPaths(ctx, g, clone, "no"); err != nil {
			return Lag{}, statusErr(err)
		}
	}
	l.Merging = st.Unmerged > 0
	if err := l.readInWay(ctx, limit, clone); err != nil {
		return Lag{}, err
	}
	return l, nil
}

// FetchUnlessTried is Fetch unless clone was fetched, or a fetch of it
// failed, within age, so a clone whose remote can't be reached is tried
// once an age, not at every call: FetchIfOld skips only after a fetch that
// worked (#661's review). The failure's own record says when it was last
// tried.
func FetchUnlessTried(ctx context.Context, clone string, age time.Duration, now time.Time) error {
	last := fetchedAt(clone)
	if st, err := os.Stat(failurePath(clone)); err == nil && st.ModTime().After(last) {
		last = st.ModTime()
	}
	if !last.IsZero() && now.Sub(last) < age {
		return nil
	}
	return Fetch(ctx, clone)
}
