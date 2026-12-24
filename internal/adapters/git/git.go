// Package git is skein's one effector that writes with git (operator,
// 28 Oct 2026; R8): `git clone` of a repo's main
// clone where it is missing, `git worktree add` of an agent's folder, for a
// launcher that makes no folder of its own, the copy of the ignored
// files a repo's .worktreeinclude names into it (D26), `git merge
// --ff-only` of the roster's own clone to its origin's default branch when
// it is behind and has nothing of its own where those commits write, and `git
// worktree remove` of an agent's folder skein added, never forced, on
// `skein remove` once it stood down clean and pushed (R3), and one `git
// commit`, of the files a new fleet wrote, on a person's key in the app
// (commit.go). It
// reads nothing and decides nothing: what to add or remove, and whether to,
// is internal/app/lifecycle's over gitread's reads, and whether to
// fast-forward the watch's: one source, one effector. A repo test holds it
// to its verbs: no push, checkout or reset, a merge only as --ff-only,
// a remove only as worktree remove, never forced, and that one commit.
//
// A clone runs with the login already on the machine, its credential
// helper or its ssh agent, and never prompts: with none, git fails and says
// so (R6).
//
// As internal/adapters/gitread does, it runs git with the repository's hooks and
// fsmonitor off, but for that commit, which is the person's own; so a clone's config runs no program as skein's user around
// the agent's guards (#231), and with none of git's repository variables, so
// a git hook's GIT_DIR never redirects it (#210). No command line here
// states a hooks setting of its own: gitrun's holds (write).
package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// Timeout bounds one add or clone: a large repository's files.
const Timeout = gitrun.MaxDeadline

// Writer is the GitWrite of this machine. Run runs each git command line;
// nil runs git. Refuse is asked of the main clone before a worktree add
// checks files out of it: an error refuses the add, naming why. The
// wiring sets it to gitread.RefuseCheckoutConfig, which refuses a program
// the clone's own config names (a filter's smudge, say); this package reads
// nothing, so it is handed in.
type Writer struct {
	Run    workspace.Runner
	Refuse func(ctx context.Context, main string) error
}

var _ workspace.GitWrite = Writer{}

// WorktreeAdd makes dir a worktree of main on branch: a new branch at base
// when create, which tracks nothing, so a push names its own branch; else
// the branch the clone has, or origin's, which git checks out tracking it.
// A dir that is already main's worktree on branch is left as it is, with
// nothing run: the add is idempotent, for every launcher.
func (w Writer) WorktreeAdd(ctx context.Context, main, dir, branch string, base workspace.Ref, create bool) error {
	argv, err := AddArgv(main, dir, branch, base, create)
	if err != nil {
		return err
	}
	if added(main, dir, branch) {
		return nil
	}
	if w.Refuse != nil {
		if err := w.Refuse(ctx, main); err != nil {
			return fmt.Errorf("git worktree add not run in %s: %w", main, err)
		}
	}
	if w.Run == nil {
		return worktreeAdd(ctx, main, dir, branch, base.Name, create)
	}
	_, err = w.Run(ctx, argv)
	return err
}

// Clone makes dir a clone of url. git refuses a dir that is there and not
// empty, so it is never written into.
func (w Writer) Clone(ctx context.Context, url, dir string) error {
	argv, err := CloneArgv(url, dir)
	if err != nil {
		return err
	}
	if w.Run == nil {
		return clone(ctx, url, dir)
	}
	_, err = w.Run(ctx, argv)
	return err
}

// CloneArgv is the git command line that clones url into dir.
func CloneArgv(url, dir string) ([]string, error) {
	if url == "" || dir == "" {
		return nil, errors.New("a clone needs its URL and its folder")
	}
	if strings.HasPrefix(url, "-") || strings.HasPrefix(dir, "-") {
		return nil, fmt.Errorf("%q is not a URL or a folder git is given", url+" "+dir)
	}
	return append(start(), "clone", "--quiet", "--", url, dir), nil
}

// start is the start of every command line, the program alone: the hooks
// and fsmonitor settings are gitrun's (write), and no line states its own.
func start() []string { return []string{program} }

// program is the one program this package runs.
const program = "git"

// AddArgv is the git command line that adds dir.
func AddArgv(main, dir, branch string, base workspace.Ref, create bool) ([]string, error) {
	for _, v := range []string{main, dir, branch, base.Name} {
		if strings.HasPrefix(v, "-") {
			return nil, fmt.Errorf("%q is not a folder or a branch git is given", v)
		}
	}
	if main == "" || dir == "" || branch == "" {
		return nil, errors.New("a worktree needs its main clone, its folder and its branch")
	}
	argv := append(start(), "-C", main, "worktree", "add")
	if !create {
		return append(argv, dir, branch), nil
	}
	if base.Name == "" {
		return nil, fmt.Errorf("a new branch %s needs the ref it starts at", branch)
	}
	return append(argv, "--no-track", "-b", branch, dir, base.Name), nil
}

// Include copies each of files, relative paths gitread.Included read, from
// main into dir, where dir lacks it: a regular file only, its mode kept, and
// never over one that is there, so a file an agent wrote stays its own.
// It says which it copied.
//
// Each side is opened as an os.Root, and every read goes through main's and
// every create through dir's, so a link on either side that leads out of its
// folder is refused, naming the path and the side, and nothing is read or
// written beyond it. A link that stays inside its folder is followed. A
// source is opened without waiting and judged by its handle: a pipe, or
// anything else not a regular file, is refused, and so is one past
// MaxInclude.
func (Writer) Include(_ context.Context, main, dir string, files []string) (copied []string, err error) {
	src, err := os.OpenRoot(main)
	if err != nil {
		return nil, fmt.Errorf("open the main clone: %w", err)
	}
	defer src.Close() //nolint:errcheck // read only
	dst, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open the worktree: %w", err)
	}
	defer func() {
		if cerr := dst.Close(); err == nil && cerr != nil {
			err = cerr
		}
	}()
	for _, f := range files {
		if !filepath.IsLocal(f) {
			return copied, fmt.Errorf("%q is not a file inside the clone", f)
		}
		did, err := copyNew(src, dst, f)
		if err != nil {
			return copied, fmt.Errorf("copy %s: %w", f, err)
		}
		if did {
			copied = append(copied, f)
		}
	}
	return copied, nil
}

// MaxInclude is the most copied of one ignored file: an .env or a token
// file is a few bytes, and a file past it is refused whole.
const MaxInclude = 256 << 20

// copyNew copies f from src to dst, unless dst has it; false when it does.
// An error says which side it was on.
func copyNew(src, dst *os.Root, f string) (bool, error) {
	// The open never waits, so a pipe at the name opens at once and its Stat
	// refuses it, and a link that stays inside the clone (.env to .env.local)
	// is followed, as the root's own open follows it.
	in, err := confine.OpenNoWait(src, f, os.O_RDONLY, 0)
	if err != nil {
		return false, fmt.Errorf("main clone side: %w", err)
	}
	defer in.Close() //nolint:errcheck // read only
	st, err := in.Stat()
	if err != nil {
		return false, fmt.Errorf("main clone side: %w", err)
	}
	if !st.Mode().IsRegular() {
		return false, fmt.Errorf("main clone side: not a regular file")
	}
	if st.Size() > MaxInclude {
		return false, fmt.Errorf("main clone side: more than the %d bytes a copy takes", int64(MaxInclude))
	}
	if err := dst.MkdirAll(filepath.Dir(f), 0o750); err != nil {
		return false, fmt.Errorf("worktree side: %w", err)
	}
	out, err := dst.OpenFile(f, os.O_WRONLY|os.O_CREATE|os.O_EXCL, st.Mode().Perm())
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("worktree side: %w", err)
	}
	n, err := io.Copy(out, io.LimitReader(in, MaxInclude+1))
	switch {
	case err != nil:
		err = fmt.Errorf("main clone side: %w", err)
	case n > MaxInclude: // it grew after the Stat
		err = fmt.Errorf("main clone side: more than the %d bytes a copy takes", int64(MaxInclude))
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = dst.Remove(f)
		return false, err
	}
	return true, nil
}
