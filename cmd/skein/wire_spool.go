package main

// The machine scope's spool, where every wrapped adapter's calls are
// recorded (7.7 rule 10), only on a run that may change something: one
// given --apply, or the hook a runtime runs, which has no dry run. A dry
// run's reads write nothing (R1). The spool is also the one the
// Orchestrator's round reads its agents' ends from, through
// spec.EventSource (D1).
//
// The same events go to skein-engine's database of the machine, several to a
// request (machineRecord).

import (
	"context"
	"os"
	"strings"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/names"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	// The folders are read once here, where the recorder is wired, as
	// wire_gitread.go reads its home (#3455).
	d, _ := readDirs() //nolint:errcheck // a state folder not read refuses each event by name, which the recorder logs
	machineRecord.To = machineEvents(d.State)
	recorder.Append = onApply(func(e spool.Event) error { return machineRecord.AppendMachine(context.Background(), d, e) }) //nolint:forbidigo // the recorder's Append takes no context, and a send has a limit of its own
	spool.Register()
}

// onApply is write, where the run that is going is applied (the session's DryRun is
// false only after --apply) or is the hook, and nothing elsewhere.
func onApply(write func(spool.Event) error) func(spool.Event) error {
	return func(e spool.Event) error {
		if cmd.Console().DryRun() && !isHook(os.Args[1:]) {
			return nil
		}
		return write(e)
	}
}

// isHook is whether args run the hook: its first word that is not a flag
// is the hook's name.
func isHook(args []string) bool {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a == names.Hook
		}
	}
	return false
}
