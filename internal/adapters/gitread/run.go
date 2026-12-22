package gitread

// The one git skein runs: every read here, the fetch, the
// ls-remote and the worktree move go through a gitrun.Git, which starts
// git at the path gitAt found with none of this process's GIT_ variables
// (a hook's GIT_DIR, a GIT_CONFIG_COUNT that names a credential.helper or a
// core.sshCommand), no system configuration, and the account's home for
// its global configuration and its login. gitrun holds each verb to its
// rules: a read runs only a subcommand that writes nothing and starts no
// program, and a write runs with every hook off.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"

	"github.com/birdtable/skein/internal/kernel/runcost"
)

// Git is the gitrun.Git skein runs git through: the git on PATH, the
// account's home (HOME, as os.UserHomeDir reads it) for its global
// configuration and its login, and MaxStatusTimeout the deadline of every
// run but one whose verb sets its own. A home that is not an absolute path
// gives a Git that reads no global configuration, and refuses a login.
func Git() (*gitrun.Git, error) {
	home, _ := os.UserHomeDir() //nolint:errcheck,forbidigo // the account's home, read here alone since gitrun hands git none of this process's environment; none reads no global configuration
	return gitOf(home)
}

// gitOf is Git with home the account's home, handed in by the caller.
func gitOf(home string) (*gitrun.Git, error) {
	p, err := gitAt()
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(home) {
		home = ""
	}
	return keptGit(gitKey{path: p, home: home, deadline: MaxStatusTimeout})
}

// gitKey is what a gitrun.Git is made of here: the git, the home and the
// deadline of its every run.
type gitKey struct {
	path, home string
	deadline   time.Duration
}

// gits are the gitrun.Gits this process made, one for each gitKey. gitrun
// keeps what it learned of its git (its version's band, a commit's tree) in
// the Git, and a Git is safe for concurrent use, so a Git made again for
// every read learned nothing and ran git version before each.
//
//nolint:gochecknoglobals // the process's own gits, as gitrun's own caches are each Git's
var (
	gitsMu sync.Mutex
	gits   = map[gitKey]*gitrun.Git{}
)

// keptGit is the Git of k, made once: each run it starts counted
// (runcost.Started).
func keptGit(k gitKey) (*gitrun.Git, error) {
	gitsMu.Lock()
	defer gitsMu.Unlock()
	if g, ok := gits[k]; ok {
		return g, nil
	}
	opts := []gitrun.Option{gitrun.WithDeadline(k.deadline), gitrun.WithOnRun(func(r gitrun.Ran) { runcost.Started("git " + r.Verb) })}
	if k.home != "" {
		opts = append(opts, gitrun.WithHome(filepath.Clean(k.home)))
	}
	g, err := gitrun.New(k.path, opts...)
	if err != nil {
		return nil, err
	}
	gits[k] = g
	return g, nil
}

// within is f run through Git under limit, a race with gitAfter: when the
// timer wins, f's context ends, git is told to stop, and the error wraps
// context.DeadlineExceeded, as a context's own timeout would, as it does
// when gitrun's own deadline ended the run; the caller's own deadline or
// cancel is its own error. A git that exited with a code other than 0 is
// "git <what>: <what it printed on stderr>".
func within[T any](parent context.Context, limit time.Duration, what string, f func(ctx context.Context, g *gitrun.Git) (T, error)) (T, error) {
	g, err := gitFor(parent)
	return withGit(parent, g, err, limit, what, f)
}

// withGit is within over g, the Git a caller made, and err, its making's
// error.
func withGit[T any](parent context.Context, g *gitrun.Git, err error, limit time.Duration, what string, f func(ctx context.Context, g *gitrun.Git) (T, error)) (T, error) {
	defer runcost.Trace("git " + what)()
	var zero T
	if err != nil {
		return zero, fmt.Errorf("git %s: %w", what, err)
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var slow atomic.Bool
	timer := gitAfter(limit)
	go func() {
		select {
		case <-timer:
			slow.Store(true)
			cancel()
		case <-ctx.Done():
		}
	}()
	out, err := f(ctx, g)
	switch {
	case parent.Err() != nil:
		return zero, fmt.Errorf("git %s: %w", what, parent.Err())
	case slow.Load(), errors.Is(err, gitrun.ErrDeadline):
		return zero, fmt.Errorf("git %s: %w", what, context.DeadlineExceeded)
	case err != nil:
		return zero, gitErr(what, err)
	}
	return out, nil
}

// gitErr is err in words: git's own stderr for a git that exited, which
// still unwraps to its *gitrun.Exited.
func gitErr(what string, err error) error {
	if ex, ok := errors.AsType[*gitrun.Exited](err); ok {
		return exited{what: what, ex: ex}
	}
	return fmt.Errorf("git %s: %w", what, err)
}

// exited is a git that exited with a code other than 0, in its own words.
type exited struct {
	what string
	ex   *gitrun.Exited
}

func (e exited) Error() string {
	return fmt.Sprintf("git %s: %s", e.what, bytes.TrimSpace(e.ex.Stderr))
}
func (e exited) Unwrap() error { return e.ex }

// git runs v in dir under limit (within) and answers its stdout.
func git(parent context.Context, limit time.Duration, dir string, v gitrun.Verb, vals ...gitrun.Value) ([]byte, error) {
	return within(parent, limit, v.Name, func(ctx context.Context, g *gitrun.Git) ([]byte, error) {
		return g.Run(ctx, folder(dir), v, gitrun.Input{}, vals...)
	})
}

// read runs git with args, fixed words a read-only subcommand takes, in dir
// under limit (git). A read its own limit ended is tried once more before it
// is unread, as a fetch and a status are: on a loaded machine one start of
// git can stall past the limit, and a read changes nothing, so a second try
// costs only its time. A deadline the caller set is its own, and not tried
// again.
func read(parent context.Context, limit time.Duration, dir string, args ...string) ([]byte, error) {
	v := verb(args[0], words(args...)...)
	v.Objects = args[0] == "rev-list"
	out, err := git(parent, limit, dir, v)
	if errors.Is(err, context.DeadlineExceeded) && parent.Err() == nil {
		out, err = git(parent, limit, dir, v)
	}
	return out, err
}

// writeVerb runs v, a Writes verb, in dir under limit, in a hooks folder of its
// own that is empty, with env, each NAME=value, besides gitrun's.
func writeVerb(parent context.Context, limit time.Duration, dir string, v gitrun.Verb, env []string, vals ...gitrun.Value) ([]byte, error) {
	return within(parent, limit, v.Name, func(ctx context.Context, g *gitrun.Git) ([]byte, error) {
		hooks, err := os.MkdirTemp("", "skein-nohooks-")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.Remove(hooks) }() //nolint:errcheck // an empty folder of the machine's temp: one left behind costs nothing
		in, err := gitrun.Path().Value(hooks)
		if err != nil {
			return nil, err
		}
		return g.Run(ctx, folder(dir), v, gitrun.Input{Hooks: in, Env: env}, vals...)
	})
}

// loginWrite runs v, a Login verb, through writeVerb. On git 2.54 and later
// gitrun refuses a verb whose configuration names a config hook, which no
// pin turns off (on git 2.56, only a hook on an event v's run may fire: an
// ls-remote fires none and runs as any account's); where gitrun refuses for
// the account's global config, loginWrite runs v once more with NoAccount:
// the account's credential helpers
// alone of its config, in its own home, so the login is made and the
// account's hook neither refuses it nor runs. Every other account logs in
// as before, its url rewrites and ssh command read. A hook the repository's
// own config names refuses the second run too.
func loginWrite(ctx context.Context, limit time.Duration, dir string, v gitrun.Verb, env []string, vals ...gitrun.Value) ([]byte, error) {
	out, err := writeVerb(ctx, limit, dir, v, env, vals...)
	if !hookRefused(err) {
		return out, err
	}
	v.NoAccount = true
	return writeVerb(ctx, limit, dir, v, env, vals...)
}

// hookRefused is whether gitrun refused a run because its configuration
// names a config hook.
func hookRefused(err error) bool {
	nr, ok := errors.AsType[*gitrun.NotReady](err)
	return ok && nr.Reason == gitrun.HookConfig
}

// folder is dir as gitrun takes it, absolute and clean; one Abs cannot read
// is given as it is, for gitrun to refuse by name.
func folder(dir string) string {
	if a, err := filepath.Abs(dir); err == nil {
		return a
	}
	return dir
}

// verb is a Verb of args, read with a cap of maxRead bytes.
func verb(name string, args ...gitrun.Arg) gitrun.Verb {
	return gitrun.Verb{Name: name, Args: args, Max: maxRead}
}

// words is a fixed argument for each of ss.
func words(ss ...string) []gitrun.Arg {
	out := make([]gitrun.Arg, len(ss))
	for i, s := range ss {
		out[i] = gitrun.Word(s)
	}
	return out
}

// rev is s as a revision gitrun takes: never an option, a range or a path.
func rev(s string) (gitrun.Value, error) { return gitrun.Rev().Value(s) }

// maxRead is the most one read prints: a listing, a count, a name.
const maxRead = 4 << 20

// transports are the ways a fetch or an ls-remote of skein's may
// reach a remote: https, http and ssh for a forge (http for one on the
// machine's own network, as git reached before gitrun), and file for a
// clone on the machine (a test's, and a roster that names a folder).
func transports() []string { return []string{"file", "http", "https", "ssh"} }

// loginEnv is what a fetch or an ls-remote of skein's is handed of
// ctx's environment (WithEnv), else this process's, besides gitrun's own: PATH, where git finds
// ssh and a credential helper written as a command, the ssh agent's socket,
// and the Git Credential Manager told never to ask a person.
func loginEnv(ctx context.Context) []string {
	env := []string{"GCM_INTERACTIVE=never"}
	for _, k := range []string{"PATH", "SSH_AUTH_SOCK"} {
		v, ok := lookup(ctx, k)
		if ok && !strings.ContainsRune(v, 0) {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// remoteURL is a new kind of a remote's address: an https, ssh or file URL,
// an scp-style address, or an absolute folder, and never an option.
func remoteURL() gitrun.Kind {
	return gitrun.NewKind("remote URL", func(s string) error {
		switch {
		case s == "" || strings.HasPrefix(s, "-"):
			return errors.New("a remote's address is not empty and never an option")
		case strings.ContainsAny(s, "\x00\n\r"):
			return errors.New("a remote's address holds no control character")
		}
		return nil
	}, nil)
}
