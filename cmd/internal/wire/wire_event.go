package wire

// Where every wrapped adapter's calls are recorded (7.7 rule 10), only on a
// run that may change something: one that acts and is no dry run, or the hook a runtime
// runs, which has no dry run. A dry run's reads write nothing (R1). The
// records go to skein-engine's database of the machine, several to a request
// (machineRecord). What reads events reads skein-engine's rows, through
// spec.EventSource (D1). The name a fleet worker's rows go under, and status
// reads held starts by, is spool's: this machine's, as its ledger chain has it.

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// machineRecord is the recorder's events on their way to the
// engine; main flushes it as the program ends.
var machineRecord = &event.Batch{} //nolint:gochecknoglobals // as recorder: this file wires it

// MachineRecordTo sends the recorder's events to to, in place of the
// engine's socket, for the program that keeps them itself, and returns a
// function that puts back what took them before.
func MachineRecordTo(to spec.MachineEvents) func() {
	was := machineRecord.To
	machineRecord.To = to
	return func() { machineRecord.To = was }
}

// sumEvery is how often a process appends the sum of its ok, fast calls
// instead of an event each: a fleet's worker asked the Engine a hundred
// times a second, a row a call.
// SKEIN_EDGE_SUM_EVERY (a Go duration, such as 1s) sets it, for the
// acceptance suite's wait; unset or not read, it is a minute.
const sumEvery = time.Minute

func sumInterval() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("SKEIN_EDGE_SUM_EVERY")); err == nil && d > 0 { //nolint:forbidigo // a tuning knob of this wiring file alone
		return d
	}
	return sumEvery
}

// hookWait is the longest a hook waits for the Engine's event rows.
const hookWait = 100 * time.Millisecond

func wireEvent() {
	// The folders are read once here, where the recorder is wired, as
	// wire_gitread.go reads its home.
	d, _ := readDirs() //nolint:errcheck // a state folder not read refuses each event by name, which the recorder logs
	machineRecord.To = machineEvents(d.State)
	recorder.Every = sumInterval()
	recorder.Append = onApply(func(e event.Event) error { return machineRecord.Add(context.Background(), e) }) //nolint:forbidigo // the recorder's Append takes no context, and a send has a limit of its own
	event.Register()
	agentrows.LocalMachine = event.LocalMachine
	spec.RegisterEvents(events) // reads of the Engine's rows
}

// events is the events skein-engine's rows hold under state. A hook waits
// for the Engine no longer than hookWait, inside its budget.
func events(state string) spec.EventSource {
	s := statusread.Events{State: state, List: cmd.Engine.List, Reads: cmd.EngineReads}
	if program.Hook() {
		s.Deadline = hookWait
	}
	return s
}

// onApply is write, where the run that is going is applied (the session's DryRun is
// false only in a run that acts) or is the hook, and nothing elsewhere.
func onApply(write func(event.Event) error) func(event.Event) error {
	return func(e event.Event) error {
		if cmd.Console().DryRun() && !program.Hook() {
			return nil
		}
		return write(e)
	}
}

// IsHook is whether args run the hook: its first word that is not a flag
// is the hook's name.
func IsHook(args []string) bool {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a == names.Hook
		}
	}
	return false
}
