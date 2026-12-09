package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// Run is one skein job's run: the job's name, the project and agent it runs
// for ("" where none is named), and the command.
type Run struct {
	Job, Project, Agent string
	// Dirs is skein's folders: the agent's scratch in its state folder.
	Dirs paths.Dirs
	Argv []string
	// Out is where the host's own lines go: skein job's, beside the
	// command's stderr (#3609)
	Out io.Writer
	// Held is the slot the run holds, which says while it runs when the
	// run last used CPU time (Held.Watch, #396); nil watches nothing.
	Held *Held
}

// Hold runs run.Argv through host with a TMPDIR of the run's own (#3599): a
// folder made for this run under the agent's scratch (its jobs folder), or
// under the TMPDIR skein job was given where no agent is named. It is handed
// to the command's tree as TMPDIR, and removed once host returns, which it
// does only once that tree has ended (launcher.HoldJob), whether the run
// passed, failed or was killed. The go-build and testkit folders of a run
// killed mid-test go with it: the killed run cannot remove them, and the
// test library cannot either. A folder that cannot be made runs nothing; one
// that cannot be removed is said, beside the run's own error. While host
// runs, run.Held's slot says when the run last used CPU time.
func Hold(ctx context.Context, host kspec.JobHost, run Run, record ...func(tree string) error) (int, error) {
	parent := os.TempDir()
	if run.Project != "" && run.Agent != "" {
		if s, err := run.Dirs.Scratch(run.Project, run.Agent); err == nil {
			parent = filepath.Join(s, "jobs")
		}
	}
	dir, err := machine.MakeTemp(parent, run.Job+"-")
	if err != nil {
		return 1, fmt.Errorf("the run's TMPDIR: %w", err)
	}
	prev, had := os.LookupEnv("TMPDIR") //nolint:forbidigo // the job's TMPDIR is read where the job is set up
	// skein job is one run in one process: the host hands the command this
	// process's environment, so the TMPDIR set here is the command's
	if err := os.Setenv("TMPDIR", dir); err != nil {
		return 1, errors.Join(fmt.Errorf("the run's TMPDIR: %w", err), machine.RemoveTemp(dir))
	}
	unwatch := func() {}
	if run.Held != nil {
		unwatch = run.Held.Watch(os.Getpid())
	}
	code, err := host(ctx, run.Out, run.Argv, record...)
	unwatch()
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
