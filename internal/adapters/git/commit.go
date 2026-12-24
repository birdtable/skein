package git

// The one commit skein makes: a new fleet's own files, when the person asks for
// it in the app. It is theirs, not skein's, so it runs their git: their name and
// email, their signing and the repo's hooks. gitrun turns hooks off for every
// run and has no commit, so this file alone starts git itself, through go-proc.
// It goes when gitrun has one with hooks on (docs/register, G-643).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-gitrun/gitenv"
	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// CommitLimit is how long a commit may take, its hooks and its signing with it:
// time for a person to answer a signing window, and no hang where a hook waits.
const CommitLimit = 2 * time.Minute

// ErrCommitSlow is a commit ended because its limit was over, with nothing
// committed.
var ErrCommitSlow = errors.New("a hook or a signing prompt took too long")

// ErrIndexBehind is a commit made whose files the repo's own index could not
// take after it.
var ErrIndexBehind = errors.New("the commit is made, but git's index could not take the files after it")

// Commit commits c's files on the branch Dir has out, and pushes nothing. It is
// made in an index of its own that starts from the branch's commit, so nothing
// a person has staged is ever in it, and one refused or cut off leaves the
// repo's index as it was. A git or a hook that refuses is an error in its own
// words. Whether a commit may be made here at all is the caller's to ask first.
func (Writer) Commit(ctx context.Context, c workspace.FileCommit) error {
	if len(c.Files) == 0 || c.Head == nil || !filepath.IsAbs(c.Dir) {
		return errors.New("git commit: no files, no folder or no reading of its branch")
	}
	r, err := commitGit(ctx, c)
	if err != nil {
		return fmt.Errorf("git commit: %w", err)
	}
	before, err := c.Head(ctx)
	if err != nil {
		return fmt.Errorf("git commit: %w", err)
	}
	own, err := os.MkdirTemp("", "skein-commit-")
	if err != nil {
		return fmt.Errorf("git commit: %w", err)
	}
	defer func() { _ = os.RemoveAll(own) }() //nolint:errcheck // an index in the machine's temp folder: one left behind costs nothing
	index := "GIT_INDEX_FILE=" + filepath.Join(own, "index")
	if before != "" {
		if err := r.run(ctx, index, "read-tree", before); err != nil {
			return err
		}
	}
	add := slices.Concat([]string{"add", "--"}, c.Files)
	if err := r.run(ctx, index, add...); err != nil {
		return err
	}
	if err := r.run(ctx, index, "commit", "--quiet", "-m", c.Message); err != nil {
		// a hook that runs after the commit can hang or fail with it made
		if at, herr := c.Head(ctx); herr != nil || at == before {
			return err
		}
	}
	if err := r.run(ctx, "", add...); err != nil {
		return fmt.Errorf("%w: %w", ErrIndexBehind, err)
	}
	return nil
}

// ownGit runs the person's git in one folder.
type ownGit struct {
	path, dir string
	env       []string
	limit     time.Duration
}

// commitGit is the git c's commit runs: the caller's environment without the
// variables that name another repository, so a hook's GIT_DIR never moves it.
func commitGit(ctx context.Context, c workspace.FileCommit) (ownGit, error) {
	e, err := environ.From(ctx)
	if err != nil {
		return ownGit{}, err
	}
	p, err := gitrun.Find()
	if err != nil {
		return ownGit{}, err
	}
	// GPG_TTY names the terminal the app is drawn on: with it gone a gpg that has
	// no window to ask in fails and says so, and never writes over the app
	env := slices.DeleteFunc(gitenv.Repo(e.List(), "GIT_TERMINAL_PROMPT=0"), func(kv string) bool { return strings.HasPrefix(kv, "GPG_TTY=") })
	limit := c.Limit
	if limit <= 0 {
		limit = CommitLimit
	}
	return ownGit{path: p, dir: c.Dir, env: env, limit: limit}, nil
}

// run runs git with args, extra beside its environment where it is not "". It
// has no terminal, so a program under it that asks at one is refused or waits
// for the limit, and never asks over the app.
func (g ownGit) run(ctx context.Context, extra string, args ...string) error {
	runcost.Started("git " + args[0])
	defer runcost.Trace("git " + args[0])()
	env := g.env
	if extra != "" {
		env = append(slices.Clone(env), extra)
	}
	res, err := proc.Run(ctx, proc.Cmd{Path: g.path, Args: args, Dir: g.dir, Env: env, Timeout: g.limit, MaxOutput: 1 << 20})
	said := string(bytes.TrimSpace(slices.Concat(res.Stderr, res.Stdout)))
	ended, _ := errors.AsType[proc.Ended](err)
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("git %s: %w", args[0], ctx.Err())
	case ended.Why == proc.WhyDeadline:
		return fmt.Errorf("git %s: %w (%s)", args[0], ErrCommitSlow, g.limit)
	case err == nil && res.End == proc.EndExited && res.Code == 0:
		return nil
	case said != "":
		return fmt.Errorf("git %s: %s", args[0], said)
	case err != nil:
		return fmt.Errorf("git %s: %w", args[0], err)
	}
	return fmt.Errorf("git %s: it ended by %s, exit %d, and said nothing", args[0], res.End, res.Code)
}
