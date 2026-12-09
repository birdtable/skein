package git

// Every git this package runs goes through a gitrun.Git (#3541): git at the
// path gitrun.Find found, none of this process's GIT_ variables, no system
// configuration, the account's home for its global configuration and its
// login, and every hook off. A write that needs no login reads none of the
// account's configuration (NoAccount). A Writer's Runner, set by a test, sees the
// command line instead and runs nothing.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-gitrun/gitrun"
)

// git is the gitrun.Git a write runs through: the git on PATH and the
// account's home (HOME) for its global configuration and its login. The git
// is gitrun.Find's: the one on PATH, or else one in the system's known
// places, as a login unit's minimal PATH misses Homebrew's.
func git() (*gitrun.Git, error) {
	p, err := gitrun.Find()
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir() //nolint:errcheck,forbidigo // the account's home, read here alone since gitrun hands git none of this process's environment; none reads no global configuration
	if !filepath.IsAbs(home) {
		home = ""
	}
	var opts []gitrun.Option
	if home != "" {
		opts = append(opts, gitrun.WithHome(filepath.Clean(home)))
	}
	return gitrun.New(p, opts...)
}

// transports are the ways a clone may reach its origin: https, http and
// ssh for a forge (http for one on the machine's own network), file for a
// clone on the machine.
func transports() []string { return []string{"file", "http", "https", "ssh"} }

// loginEnv is what a clone is handed of this process's environment
// besides gitrun's own: PATH, where git finds ssh and a credential helper
// written as a command, the ssh agent's socket, and the Git Credential
// Manager told never to ask a person (R6).
func loginEnv() []string {
	env := []string{"GCM_INTERACTIVE=never"}
	for _, k := range []string{"PATH", "SSH_AUTH_SOCK"} {
		v, ok := os.LookupEnv(k) //nolint:forbidigo // the login's PATH and ssh agent, named one by one, since gitrun hands git none of this process's environment
		if ok && !strings.ContainsRune(v, 0) {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// remoteURL is a new kind of a clone's origin: a URL, an scp-style address
// or a folder, never an option.
func remoteURL() gitrun.Kind {
	return gitrun.NewKind("remote URL", func(s string) error {
		switch {
		case strings.HasPrefix(s, "-"):
			return errors.New("an origin is never an option")
		case strings.ContainsAny(s, "\n\r"):
			return errors.New("an origin holds no line break")
		}
		return nil
	}, nil)
}

// words is a fixed argument for each of ss.
func words(ss ...string) []gitrun.Arg {
	out := make([]gitrun.Arg, len(ss))
	for i, s := range ss {
		out[i] = gitrun.Word(s)
	}
	return out
}

// write runs v, a Writes verb with Timeout its deadline, in dir, in a hooks
// folder of its own that is empty. A git that exited is "git <what>: <what
// it printed on stderr>"; one ended by ctx or its deadline is told to stop
// and given gitrun's grace to take its lock files away.
func write(ctx context.Context, what, dir string, v gitrun.Verb, env []string, vals ...gitrun.Value) error {
	_, err := writeIn(ctx, what, dir, v, gitrun.Input{Env: env}, vals...)
	return err
}

// writeIn is write with in handed to git (its Stdin, its Index), answering
// what git printed on stdout.
func writeIn(ctx context.Context, what, dir string, v gitrun.Verb, in gitrun.Input, vals ...gitrun.Value) ([]byte, error) {
	g, err := git()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", what, err)
	}
	hooks, err := os.MkdirTemp("", "skein-nohooks-")
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", what, err)
	}
	defer func() { _ = os.Remove(hooks) }() //nolint:errcheck // an empty folder of the machine's temp: one left behind costs nothing
	if in.Hooks, err = gitrun.Path().Value(hooks); err != nil {
		return nil, fmt.Errorf("git %s: %w", what, err)
	}
	v.Max, v.Writes, v.Deadline = 1<<20, true, Timeout
	out, err := g.Run(ctx, dir, v, in, vals...)
	switch {
	case err == nil:
		return out, nil
	case ctx.Err() != nil:
		return nil, fmt.Errorf("git %s: %w", what, ctx.Err())
	}
	if ex, ok := errors.AsType[*gitrun.Exited](err); ok && len(bytes.TrimSpace(ex.Stderr)) > 0 {
		return nil, fmt.Errorf("git %s: %s", what, bytes.TrimSpace(ex.Stderr))
	}
	return nil, fmt.Errorf("git %s: %w", what, err)
}

// path is p as a gitrun Path: absolute and clean.
func path(p string) (gitrun.Value, error) {
	if a, err := filepath.Abs(p); err == nil {
		p = a
	}
	return gitrun.Path().Value(p)
}

// clone runs git clone of url into dir, logged in as the account. On git
// 2.54 and later gitrun refuses a clone whose configuration names a config
// hook, which no pin turns off; where the account's global config names
// one, the clone runs once more with NoAccount (#3541): the account's
// credential helpers alone of its config, in its own home, so the login is
// made and the account's hook neither refuses it nor runs. Every other
// account clones as before, its url rewrites and ssh command read.
func clone(ctx context.Context, url, dir string) error {
	kind := remoteURL()
	u, err := kind.Value(url)
	if err != nil {
		return err
	}
	d, err := path(dir)
	if err != nil {
		return err
	}
	v := gitrun.Verb{Name: "clone", Args: append(words("clone", "--quiet", "--"), gitrun.Slot(kind), gitrun.Slot(gitrun.Path())),
		Transports: transports(), Login: true}
	err = write(ctx, "clone", filepath.Clean(os.TempDir()), v, loginEnv(), u, d)
	if nr, ok := errors.AsType[*gitrun.NotReady](err); ok && nr.Reason == gitrun.HookConfig {
		// refused before git started: dir is as it was
		v.NoAccount = true
		err = write(ctx, "clone", filepath.Clean(os.TempDir()), v, loginEnv(), u, d)
	}
	return err
}

// worktreeAdd runs git worktree add of dir in main: on branch, or, to
// create it, on a new branch at base.
func worktreeAdd(ctx context.Context, main, dir, branch, base string, create bool) error {
	m, err := path(main)
	if err != nil {
		return err
	}
	d, err := path(dir)
	if err != nil {
		return err
	}
	b, err := gitrun.Rev().Value(branch)
	if err != nil {
		return err
	}
	// NoAccount: an add needs nothing of the account's config, and a hook
	// it names, on any event, is refused by gitrun on git 2.54 and later
	// (#3541's regression on v0.2.3); unread, git runs none of it either
	v := gitrun.Verb{Name: "worktree-add", Args: words("worktree", "add"), NoAccount: true}
	vals := []gitrun.Value{}
	if create {
		at, err := gitrun.Rev().Value(base)
		if err != nil {
			return err
		}
		v.Args = append(append(v.Args, words("--no-track", "-b")...), gitrun.Slot(gitrun.Rev()), gitrun.Word("--"), gitrun.Slot(gitrun.Path()), gitrun.Slot(gitrun.Rev()))
		vals = append(vals, b, d, at)
	} else {
		v.Args = append(v.Args, gitrun.Word("--"), gitrun.Slot(gitrun.Path()), gitrun.Slot(gitrun.Rev()))
		vals = append(vals, d, b)
	}
	return write(ctx, "worktree add", m.String(), v, nil, vals...)
}

// fastForward runs git merge --ff-only of origin's branch in clone.
func fastForward(ctx context.Context, clone, branch string) error {
	c, err := path(clone)
	if err != nil {
		return err
	}
	argv, err := FastForwardArgv(c.String(), branch)
	if err != nil {
		return err
	}
	// the merge's words are FastForwardArgv's after git, its -c pairs and
	// -C: the one place the adapter spells its merge (oneinterface's guard)
	merge := argv[len(hooksOff())+2:]
	r, err := gitrun.Rev().Value(merge[len(merge)-1])
	if err != nil {
		return err
	}
	// NoAccount, as worktreeAdd's: a fast-forward makes no commit and needs
	// nothing of the account's config
	v := gitrun.Verb{Name: "merge-ff-only", Args: append(words(merge[:len(merge)-1]...), gitrun.Slot(gitrun.Rev())), NoAccount: true}
	return write(ctx, "merge --ff-only", c.String(), v, nil, r)
}
