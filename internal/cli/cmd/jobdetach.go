package cmd

// skein job --detach and skein job wait: a run that outlives the call that
// started it. --detach starts skein job <name> -- <command> in a session of
// its own and prints the run's id; the run keeps its slot, its log and its
// exit in the state folder (internal/jobs/runs.go), and wait reads them from
// any later call, however long the run took.

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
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

// StartJobRun starts a run's program detached and gives its pid and its
// start, and JobRunAlive says whether a pid still is the process that began
// at a start: the binary's wiring, as EngineJobHistory.
var (
	StartJobRun func(program string, args []string, dir string, env []string, log string) (pid int, start string, err error) //nolint:gochecknoglobals // the binary's wiring
	JobRunAlive func(pid int, start string) spec.Tri                                                                         //nolint:gochecknoglobals // the binary's wiring
)

// waitLogLines is how much of a run's log wait prints when it ends.
const waitLogLines = 20

// jobDetach starts o's run detached and prints its id.
func jobDetach(d paths.Dirs, o JobOptions) int {
	all, err := jobs.Machine(d)
	if err != nil {
		return ending.As(ending.NotReady, ui.Die("%v", err))
	}
	_, ok := all[o.Name]
	switch {
	case o.Name == "":
		return ending.As(ending.Usage, ui.Die("give the job's name, then -- and the command: skein job heavy-test --detach -- npm test"))
	case !ok:
		return ending.As(ending.Usage, ui.Die("machine.toml has no [jobs.%s]; it has %s", o.Name, cmp.Or(strings.Join(slices.Sorted(maps.Keys(all)), ", "), "none")))
	case len(o.Argv) == 0:
		return ending.As(ending.Usage, ui.Die("give the command after --: skein job %s --detach -- npm test", o.Name))
	}
	if n, ok := jobs.Outside(all, o.Name, o.Argv); ok {
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s needs the %s job's slot, not %s's: run it as skein job %s -- %s", n.Part, n.Job, o.Name, n.Job, n.Part))))
	}
	program, err := os.Executable() //nolint:forbidigo // the run is this skein again, by its own path
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not find skein's own program: %v", err))
	}
	dir, err := os.Getwd() //nolint:forbidigo // cli.config.3: the run starts where its caller is
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the folder to run in: %v", err))
	}
	now := time.Now()
	id, err := jobs.NewDetached(d, now)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	log, _ := jobs.DetachedLog(d, id) //nolint:errcheck // the id is one NewDetached made
	args := append([]string{"job", o.Name, "--"}, o.Argv...)
	env := append(os.Environ(), jobs.DetachedEnv+"="+id) //nolint:forbidigo // cli.config.3: the run has its caller's environment
	if StartJobRun == nil {
		return ending.As(ending.NotReady, ui.Die("this skein cannot start a detached run"))
	}
	pid, start, err := StartJobRun(program, args, dir, env, log)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not start the run: %v", err))
	}
	command, _ := jobs.MaskedCommand(o.Argv)
	if err := jobs.WriteDetached(d, jobs.Detached{ID: id, Job: o.Name, Command: command, PID: pid, Start: start, Started: now}); err != nil {
		return ending.As(ending.Failed, ui.Die("the run %s started, but its record was not kept: %v", id, err))
	}
	out, errOut := Console().Passthrough()
	_, _ = fmt.Fprintln(out, id)                                                                                  //nolint:errcheck // a stdout that fails has no one to tell
	_, _ = fmt.Fprintf(errOut, "skein: %s runs detached; read its verdict with: skein job wait %s\n", o.Name, id) //nolint:errcheck // a stderr that fails has no one to tell
	return 0
}

// JobWaitOptions are job wait's arguments: the run's id, and how long to
// wait for it, 0 for as long as it runs.
type JobWaitOptions struct {
	ID      string
	Timeout time.Duration
}

// JobWait waits for a detached run to end and exits with its code, after
// the last of its log. A wait that times out says the run still runs.
func JobWait(d paths.Dirs, o JobWaitOptions) int {
	end := time.Time{}
	if o.Timeout > 0 {
		end = time.Now().Add(o.Timeout)
	}
	for {
		run, exit, err := jobs.ReadDetached(d, o.ID)
		if errors.Is(err, jobs.ErrNoDetached) {
			return ending.As(ending.Usage, ui.Die("%v: skein keeps a run's record for a week", err))
		}
		if err != nil {
			return ending.As(ending.Failed, ui.Die("the run %s could not be read: %v", o.ID, err))
		}
		if exit != nil {
			return waitEnded(d, run, exit.Code, fmt.Sprintf("ended with exit %d", exit.Code))
		}
		if JobRunAlive != nil && JobRunAlive(run.PID, run.Start) == spec.No {
			// the process may have written its exit just before it went
			if _, exit, err := jobs.ReadDetached(d, o.ID); err == nil && exit != nil {
				return waitEnded(d, run, exit.Code, fmt.Sprintf("ended with exit %d", exit.Code))
			}
			return waitEnded(d, run, 1, "died before it wrote an exit, so it has no verdict: run it again")
		}
		if !end.IsZero() && !time.Now().Before(end) {
			return ending.As(ending.Busy, ui.End(ui.Refused(fmt.Sprintf("%s still runs after %s: ask again with skein job wait %s", o.ID, o.Timeout, o.ID))))
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// waitEnded prints the end of run and its log's tail, and returns code.
func waitEnded(d paths.Dirs, run jobs.Detached, code int, what string) int {
	tail, _ := jobs.LogTail(d, run.ID, waitLogLines) //nolint:errcheck // a log that can't be read is not the verdict
	out, _ := Console().Passthrough()
	_, _ = fmt.Fprintf(out, "%s (%s) %s\n", run.ID, run.Job, what) //nolint:errcheck // a stdout that fails has no one to tell
	if tail != "" {
		_, _ = fmt.Fprintln(out, tail) //nolint:errcheck // the log is printed as the run wrote it, lines and all
	}
	return code
}
