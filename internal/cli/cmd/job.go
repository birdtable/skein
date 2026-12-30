package cmd

// job, the machine's heavy-job slots. The agent-facing
// interface:
//
//	skein job <name> -- <command…>   wait for a slot, run the command holding it, exit with its status
//	skein job                        every job's slots: who holds each, since when, and who waits
//	skein job <name> --detach -- …   the same run in a session of its own (jobdetach.go)
//
// and skein's plugin's PreToolUse hook (internal/hook, MachineJobs) denies a
// bare command a job needs, naming the wrapper; it fails open.
//
// The slot is held by skein job alone, never passed to its command, so a crash
// or a kill -9 frees it at once, and otherwise until every process of the
// command's tree has exited. Waiting costs wall time and no tokens. E2E goes
// first (first = ["e2e"] unless a job names its own), from any project, then
// whoever asked first: the queue is the machine's, and skein job prints each
// job's rule and why each waiter is where it is. Jobs a [pools.<name>] names
// share its slots and one queue, and a run carries only its own job's
// commands.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/app/jobtake"
	"github.com/birdtable/skein/internal/app/owners"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// JobOptions are job's arguments.
type JobOptions struct {
	Name               string
	Argv               []string
	JSON, Shell, Again bool // Again runs a command that proves a tier on a tree already proven
	// Detach starts the run in a session of its own and prints its id at
	// once; RunID, which --detach alone gives, is the run this process is.
	Detach bool
	RunID  string
}

// Job runs o.Argv holding one of o.Name's slots, or with no name lists
// every job's slots.
func Job(d paths.Dirs, o JobOptions) int {
	switch {
	case o.Detach:
		return jobDetach(d, o)
	case o.RunID != "":
		return jobDetached(d, o)
	}
	return jobRun(d, o)
}

// jobRun is Job in this process.
func jobRun(d paths.Dirs, o JobOptions) int {
	all, err := jobs.Machine(d)
	if err != nil {
		return ending.As(ending.NotReady, ui.Die("%v", err))
	}
	if o.Name == "" {
		return jobList(d, all, o.JSON)
	}
	j, refused := jobAsked(all, o)
	if refused != 0 {
		return refused
	}
	dir, shell, err := jobs.Prepared(d, o.Name, j, o.Shell, os.Getenv) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%v", err))
	}
	signals, err := jobs.SignalsOf(o.Name, j, spec.Wired.SignalBlock())
	if err != nil {
		return ending.As(ending.Refused, ui.End(ui.Refused(err.Error())))
	}
	called, unwatch := context.Background(), func() {} //nolint:forbidigo // the command has no context of its own: this is its root, as signal.NotifyContext was on main
	if o.RunID == "" {
		// a detached run outlives the call that started it
		called, unwatch = jobs.WhileCalled(called)
	}
	defer unwatch()
	ctx, stop := proc.StopContext(called)
	defer stop()
	project, agent, kind := jobs.Identity(d, os.Getenv, os.Getwd) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
	// a slot file is read by every agent on the machine, so it holds the command masked
	command, masked := jobs.MaskedCommand(o.Argv)
	s := jobs.Spec{Dir: dir, Slots: j.Slots, Holder: jobs.Holder{Job: o.Name, Project: project, Agent: agent, Kind: kind,
		Priority: jobs.Priority(j, agent, kind), PID: os.Getpid(), Command: command, Shell: shell, Unconfined: signals.Open}}
	// job's own lines go where its command's stderr goes
	_, errOut := Console().Passthrough()
	tellf := func(format string, a ...any) { _, _ = fmt.Fprintf(errOut, format, a...) } //nolint:errcheck // a stderr that fails has no one to tell
	if masked > 0 {
		tellf("skein: %s\n", jobs.MaskedNote(masked))
	}
	if jobs.Quick(j, o.Argv) {
		return passed(jobs.RunQuick(called, stop, jobs.QuickRun{Name: o.Name, Job: j, Argv: o.Argv, Out: errOut, Host: spec.Wired.HoldJob, Shell: shell, Signals: signals}))
	}
	h, said := jobs.Nested(d, all, o.Name, os.Getenv(spec.EnvJob), time.Now()) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
	if h != nil {
		tellf("skein: %s\n", said)
	}
	// the waiter is told its place, who is ahead, and why it is there
	s.Waiting = func(held, ahead []jobs.Holder) {
		tellf("skein: %s; it %s (in turn: %s)\n", jobs.QueuedLine(j.Queue(o.Name), s.Holder.Project, held, ahead), jobs.Why(j, s.Holder), jobs.Order(j))
	}
	spec.Mark("ask")
	take := jobtake.Ask(d, project, agent, o.Name, command).Keeping(jobHistoryOf(d, kind, s.Holder.Priority))
	if take.Proven(ctx, jobs.Proves(j, o.Argv), o.Again, tellf) {
		return 0
	}
	spec.Mark("history+proven")
	if h == nil {
		room := jobs.Room{Dirs: d, Jobs: all, Name: o.Name, Needs: memoryNeeds(ctx, d, all), Mark: os.Getenv(spec.EnvJob), Out: errOut} //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
		spec.Mark("NEW memory needs")
		h, err = jobs.AcquireClocked(ctx, s, os.Getenv, jobs.Floor(d, errOut), room.Short(), func(why string) { tellf("skein: %s\n", why) }) //nolint:forbidigo // cli.config.3: nothing hands the surface its environment, and hatch's hang clock pauses while it waits
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("no %s slot: %v", o.Name, err))
	}
	spec.Mark("disk again")
	take.Taken(ctx, h.Slot, tellf)
	spec.Mark("after")
	stop() // the command gets the signals now, through HoldJob, and ends with its caller
	code, err := jobs.Hold(called, spec.Wired.HoldJob, jobs.Run{Job: o.Name, Argv: o.Argv, Out: errOut, Held: h, Cores: j.Cores, Env: j.Env, Shell: shell, Signals: signals}, h.RecordTree)
	take.Unconfined(signals.Open)
	take.Release(context.WithoutCancel(ctx), h.Release, code, tellf)
	if err != nil {
		tellf("skein: %v\n", err)
	}
	return passed(code)
}

// jobAsked is the job o names, or the exit of a run refused before it asks
// for a slot, said.
func jobAsked(all map[string]roster.Job, o JobOptions) (roster.Job, int) {
	j, err := jobs.Named(all, o.Name, o.Argv)
	if err != nil {
		return j, ending.As(ending.Usage, ui.Die("%v", err))
	}
	if err := jobs.Unread(o.Argv); err != nil {
		return j, ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("this command can't be read, so which job's slot it needs is not known, and nothing ran: %v. Close every quote and bracket, or put the script in a file and run the file", err))))
	}
	if n, ok := jobs.Outside(all, o.Name, o.Argv); ok {
		// one wrapper holds one job's slots: a heavy-test run never rides in a check slot
		return j, ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s needs the %s job's slot, not %s's: run it as skein job %s -- %s", n.Part, n.Job, o.Name, n.Job, n.Part))))
	}
	return j, 0
}

// JobStop stops the caller's runs of name's job, or every job's (jobs.StopRuns).
func JobStop(d paths.Dirs, name string, apply bool) int {
	who := jobs.Caller(os.Getenv)                                          //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
	lines, err := jobs.StopRuns(context.Background(), d, name, who, apply) //nolint:forbidigo // the command has no context of its own, as on main (the line only takes the run's Dirs)
	for _, l := range lines {
		con.Info("%s", l)
	}
	switch {
	case errors.Is(err, jobs.ErrMachine):
		return ending.As(ending.NotReady, ui.Die("%v", err))
	case errors.Is(err, jobs.ErrSessionID), errors.Is(err, jobs.ErrNoJob):
		return ending.As(ending.Usage, ui.Die("%v", err))
	case err != nil:
		return ending.As(ending.Refused, ui.End(ui.Refused(err.Error())))
	case !apply:
		return dryRan("nothing stopped")
	}
	return ui.End(ui.Done(plural(len(lines), "run", "runs") + " stopped"))
}

// jobList prints every job's slots and its queue, read now: a pool's once,
// as one queue, naming its jobs, and each agent with its lead and roster.
// --json keeps a key per job, each its pool's slots where it is in one,
// the pools where there are any, and each agent's owner under "owners".
func jobList(d paths.Dirs, all map[string]roster.Job, asJSON bool) int {
	qs, err := jobs.Queues(d, all)
	masked := jobs.MaskQueues(qs) // a slot file an older skein wrote holds its command raw until released
	book := owners.New(d)         // each agent's lead and roster: a holder may be another project's
	switch {
	case errors.Is(err, jobs.ErrSlotsUnread):
		return ending.As(ending.Failed, ui.Die("%v", err))
	case err != nil:
		return ending.As(ending.NotReady, ui.Die("%v", err))
	case asJSON:
		return printJSON(book.Into(jobs.Listing(qs), jobs.Everyone(qs)))
	case len(qs) == 0:
		con.Log("%s", con.Note("machine.toml has no [jobs]: nothing waits for a slot"))
		return 0
	}
	for _, q := range qs {
		st := q.Status
		con.Log("%s", con.Bold(q.Title())+con.Note(fmt.Sprintf(": %d of %d slots free, %d waiting; in turn: %s", st.Free, q.Rule.Slots, len(st.Waiting), jobs.Order(q.Rule))))
		for _, h := range st.Holders {
			con.Info("%s%s%s%s%s", con.Column(fmt.Sprintf("slot %d", h.Slot), 10), con.Column(h.Who(), 24), con.Column(h.Process(), 24), con.Bold(q.StallNote(h, time.Now())), con.Note(book.Note(h)+"since "+clock.HM(h.Since)+": "+q.Asked(h)+h.Command+jobs.ShellMark(h)+jobs.OpenMark(h)))
		}
		for i, h := range st.Waiting {
			con.Info("%s%s%s", con.Column(ordinal(i+1), 10), con.Column(h.Who(), 24), con.Note(book.Note(h)+"since "+clock.HM(h.Since)+", "+q.Why(h)+": "+q.Asked(h)+h.Command))
		}
	}
	for _, l := range jobs.OutsideJobs(all) {
		con.Log("%s", con.Note(l))
	}
	if masked > 0 {
		con.Log("%s", con.Note(jobs.MaskedNote(masked)))
	}
	return 0
}
