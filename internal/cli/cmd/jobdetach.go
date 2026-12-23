package cmd

// skein job --detach and skein job wait: a run that outlives the call that
// started it, for a caller whose tool ends a command after a time (Claude
// Code's Bash, 600 s). --detach starts skein job <name> -- <command> in a
// session of its own and prints the run's id; the run waits for its slot,
// holds it, and keeps its log and its exit (internal/jobs/runs.go), which
// wait reads from any later call.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// StartJobRun starts program detached and gives its pid and its start, and
// JobRunAlive whether that process still runs: the binary's wiring
// (cmd/internal/wire/wire_proc.go), as EngineJobHistory.
var (
	StartJobRun func(program string, args []string, dir string, env []string, log string) (pid int, start string, err error) //nolint:gochecknoglobals // the binary's wiring
	JobRunAlive spec.Liveness                                                                                                //nolint:gochecknoglobals // the binary's wiring
)

// jobProgram is the skein a detached run is: this one.
var jobProgram = os.Executable //nolint:gochecknoglobals // test seam: a test's own program is no skein

// RunIDFlag is the flag --detach hands its run the id with. A flag and no
// variable: the command inherits every variable, and a skein job inside it
// would keep its own exit as the run's.
const RunIDFlag = "run-id"

// waitLogLines is how much of a run's log wait prints.
const waitLogLines = 20

// jobDetach starts o's run detached and prints its id. What can be refused
// before a slot is asked for is refused here, where the caller reads it.
func jobDetach(d paths.Dirs, o JobOptions) int {
	all, err := jobs.Machine(d)
	if err != nil {
		return ending.As(ending.NotReady, ui.Die("%v", err))
	}
	if _, refused := jobAsked(all, o); refused != 0 {
		return refused
	}
	if StartJobRun == nil {
		return ending.As(ending.NotReady, ui.Die("this skein cannot start a detached run"))
	}
	program, err := jobProgram()
	if err != nil {
		return ending.As(ending.Failed, ui.Die("skein's own program is not known: %v", err))
	}
	dir, err := os.Getwd()
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the folder to run in is not known: %v", err))
	}
	run := jobs.Detached{Job: o.Name, Started: time.Now()}
	run.Command, _ = jobs.MaskedCommand(o.Argv)
	if run.ID, err = jobs.NewDetached(d, run.Started); err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	log, err := jobs.DetachedLog(d, run.ID)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	run.PID, run.Start, err = StartJobRun(program, detachedArgs(o, run.ID), dir, detachedEnv(os.Environ()), log) //nolint:forbidigo // cli.config.3: the run has its caller's environment
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the run was not started: %v", err))
	}
	if err := jobs.KeepDetached(d, run); err != nil {
		return ending.As(ending.Failed, ui.Die("the run started as process %d, and skein job wait can't read it, since its record was not kept: %v; its log is %s", run.PID, err, log))
	}
	out, errOut := Console().Passthrough()
	_, _ = fmt.Fprintln(out, run.ID)                                                                                                  //nolint:errcheck // a stdout that fails has no one to tell
	_, _ = fmt.Fprintf(errOut, "skein: %s runs on its own; read how it ended with: skein job wait %s --timeout 9m\n", o.Name, run.ID) //nolint:errcheck // a stderr that fails has no one to tell
	return 0
}

// detachedEnv is env, the caller's, without the slot a run it is inside holds:
// a detached run outlives that run and is not inside it.
func detachedEnv(env []string) []string {
	return slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, spec.EnvJob+"=") })
}

// detachedArgs is the command line of o's run as id.
func detachedArgs(o JobOptions, id string) []string {
	args := []string{"job", o.Name, "--" + RunIDFlag + "=" + id}
	if o.Shell {
		args = append(args, "--shell")
	}
	if o.Again {
		args = append(args, "--again")
	}
	return append(append(args, "--"), o.Argv...)
}

// jobDetached is the run --detach started, in its own process: a run as any
// other, whose exit is kept.
func jobDetached(d paths.Dirs, o JobOptions) int {
	code := jobRun(d, o)
	if err := jobs.EndDetached(d, o.RunID, jobs.DetachedEnd{Code: code, Ended: time.Now()}); err != nil {
		_, errOut := Console().Passthrough()
		_, _ = fmt.Fprintf(errOut, "skein: the run ended with exit %d, which was not kept: %v\n", code, err) //nolint:errcheck // a stderr that fails has no one to tell
	}
	return code
}

// JobWaitOptions are job wait's arguments: the run's id, and how long to
// wait for its end, 0 for as long as it runs.
type JobWaitOptions struct {
	ID      string
	Timeout time.Duration
	JSON    bool
}

// JobWait waits for a detached run to end, prints how it did with the last
// of its log, and exits with the command's own status. A run still going at
// the timeout is busy, and one whose process is gone with no exit has no
// verdict and fails; --json's state tells either from a command that exited
// with the same number.
func JobWait(ctx context.Context, d paths.Dirs, o JobWaitOptions) int {
	if JobRunAlive == nil {
		return ending.As(ending.NotReady, ui.Die("this skein cannot read a detached run"))
	}
	if o.Timeout > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, o.Timeout)
		defer stop()
	}
	v, err := jobs.Await(ctx, d, o.ID, JobRunAlive)
	switch {
	case errors.Is(err, jobs.ErrNoDetached):
		return ending.As(ending.Usage, ui.Die("%v: a run is kept for a week after it ends", err))
	case err != nil:
		return ending.As(ending.Failed, ui.Die("the run %s could not be read: %v", o.ID, err))
	}
	code := waitCode(v)
	if o.JSON {
		if printed := printJSON(v); printed != 0 {
			return printed
		}
		return code
	}
	out, errOut := Console().Passthrough()
	_, _ = fmt.Fprintf(out, "%s %s\n", v.ID, waitWords(v)) //nolint:errcheck // a stdout that fails has no one to tell
	tail, err := jobs.LogTail(v.Log, waitLogLines)
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "skein: the run's log was not read: %v\n", err) //nolint:errcheck // a stderr that fails has no one to tell
	}
	if tail != "" {
		_, _ = fmt.Fprintln(out, tail) //nolint:errcheck // the log as the run wrote it, line breaks and all
	}
	return code
}

// waitCode is the exit of a wait that read v.
func waitCode(v jobs.Verdict) int {
	switch {
	case v.Exit != nil:
		return *v.Exit
	case v.State == jobs.DetachedLost:
		return ending.Code(ending.Failed)
	}
	return ending.Code(ending.Busy)
}

// waitWords is how the run v stands, in a line, with where its whole log is.
func waitWords(v jobs.Verdict) string {
	how := "still runs: ask again with skein job wait " + v.ID
	switch {
	case v.Exit != nil:
		how = fmt.Sprintf("ended with exit %d after %s", *v.Exit, v.Ended.Sub(v.Started).Round(time.Second))
	case v.State == jobs.DetachedLost:
		how = "has no verdict: its process is gone and kept no exit. Run it again"
	}
	return fmt.Sprintf("(%s: %s) %s. Its log is %s", v.Job, v.Command, how, v.Log)
}
