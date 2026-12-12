package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"

	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// Run is one skein job's run: the job's name and the command.
type Run struct {
	Job  string
	Argv []string
	// Root is where the run's TMPDIR is made; "" is ShortRoot.
	Root string
	// Out is where the host's own lines go: skein job's, beside the
	// command's stderr
	Out io.Writer
	// Held is the slot the run holds, which says while it runs when the
	// run last used CPU time (Held.Watch, #396); nil watches nothing.
	Held *Held
	// Cores is the job's cores key: the run's GOMAXPROCS and go's -p, so
	// its build, tests and linter keep to the cores the job's slot is
	// worth. 0 leaves them as they are.
	Cores int
	// Shell is the shell the command runs through, interactive (Shell,
	// ShellArgv), "" for none: the command's program runs itself.
	Shell string
}

// ShortRoot is where a run's TMPDIR is made: a short path, so a socket a
// tool makes under it stays inside the system's limit on a socket's path
// (104 bytes on macOS). A folder in an agent's scratch is about 80 bytes
// before the tool's own name, and tsx's IPC socket failed with EINVAL
// there. Where it is not a folder, the run's is made under the
// TMPDIR skein job was given.
const ShortRoot = "/tmp"

// Hold runs run.Argv through host with a TMPDIR of the run's own: a
// folder made for this run under run.Root, named skj- and a random tail,
// whoever the run is for. It is handed to the command's tree as TMPDIR, and
// removed once host returns, which it does only once that tree has ended
// (launcher.HoldJob), whether the run passed, failed or was killed. The
// go-build and testkit folders of a run killed mid-test go with it: the
// killed run cannot remove them, and the test library cannot either. A
// folder that cannot be made runs nothing; one that cannot be removed is
// said, beside the run's own error. While host runs, run.Held's slot says
// when the run last used CPU time.
func Hold(ctx context.Context, host kspec.JobHost, run Run, record ...func(tree string) error) (int, error) {
	root := run.Root
	if root == "" {
		root = ShortRoot
	}
	dir, err := machine.MakeTempUnder(root, "skj-")
	if err != nil {
		return 1, fmt.Errorf("the run's TMPDIR: %w", err)
	}
	prev, had := os.LookupEnv("TMPDIR") //nolint:forbidigo // the job's TMPDIR is read where the job is set up
	// skein job is one run in one process: the host hands the command this
	// process's environment, so the TMPDIR set here is the command's
	if err := os.Setenv("TMPDIR", dir); err != nil {
		return 1, errors.Join(fmt.Errorf("the run's TMPDIR: %w", err), machine.RemoveTemp(dir))
	}
	restoreCores, err := setCores(run.Cores)
	if err != nil {
		return 1, errors.Join(err, machine.RemoveTemp(dir))
	}
	unwatch := func() {}
	if run.Held != nil {
		unwatch = run.Held.Watch()
	}
	argv := run.Argv
	if run.Shell != "" {
		if run.Out != nil {
			_, _ = fmt.Fprintf(run.Out, "skein: %s\n", ShellNote(run.Shell)) //nolint:errcheck // a stderr that fails has no one to tell
		}
		argv = ShellArgv(run.Shell, os.Getenv("PATH"), run.Argv) //nolint:forbidigo // the caller's PATH, set again after the shell's startup files
	}
	code, err := host(ctx, run.Out, argv, record...)
	unwatch()
	err = errors.Join(err, restoreCores())
	restore := os.Unsetenv("TMPDIR")
	if had {
		restore = os.Setenv("TMPDIR", prev)
	}
	if restore != nil {
		err = errors.Join(err, fmt.Errorf("TMPDIR was not set back: %w", restore))
	}
	if rerr := machine.RemoveTemp(dir); rerr != nil {
		err = errors.Join(err, fmt.Errorf("the run's TMPDIR %s was not removed: %w", dir, rerr))
	}
	return code, err
}

// setCores gives the process, and so the command it hands its
// environment to, GOMAXPROCS=n, go's -p=n at the end of GOFLAGS and
// SKEIN_CORES=n (kspec.EnvCores), and returns what puts them back. n of 0
// only takes SKEIN_CORES away, so a session's figure is never the job's,
// and leaves the rest as it was.
func setCores(n int) (func() error, error) {
	var undo []func() error
	set := func(key, val string) error {
		prev, had := os.LookupEnv(key) //nolint:forbidigo // the job's environment is read where the job is set up
		err := os.Unsetenv(key)
		if val != "" {
			err = os.Setenv(key, val)
		}
		if err != nil {
			return err
		}
		undo = append(undo, func() error {
			if had {
				return os.Setenv(key, prev)
			}
			return os.Unsetenv(key)
		})
		return nil
	}
	restore := func() error {
		var err error
		for _, u := range undo {
			err = errors.Join(err, u())
		}
		return err
	}
	if n <= 0 {
		if err := set(kspec.EnvCores, ""); err != nil {
			return restore, errors.Join(fmt.Errorf("the run's %s: %w", kspec.EnvCores, err), restore())
		}
		return restore, nil
	}
	flags := strings.TrimSpace(os.Getenv("GOFLAGS") + fmt.Sprintf(" -p=%d", n)) //nolint:forbidigo // as above
	for _, kv := range [][2]string{{"GOMAXPROCS", strconv.Itoa(n)}, {"GOFLAGS", flags}, {kspec.EnvCores, strconv.Itoa(n)}} {
		if err := set(kv[0], kv[1]); err != nil {
			return restore, errors.Join(fmt.Errorf("the run's %s: %w", kv[0], err), restore())
		}
	}
	return restore, nil
}

// CoreWarnings are what is wrong with c's jobs' cores on this machine:
// slots x cores past its cores less the reserve. Said by check, never a
// refusal, as its other [jobs] lines are.
func CoreWarnings(c machine.Config) []string {
	var out []string
	for _, err := range c.CoreErrors(runtime.NumCPU()) {
		out = append(out, err.Error())
	}
	return out
}
