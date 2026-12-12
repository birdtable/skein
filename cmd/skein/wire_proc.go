package main

// The process table the launch check reads through spec.Processes: the
// liveness of a record's pid and the command lines of the runtime's
// program, each read recorded; the Engine's start where no service
// runs it, each start recorded; and whether this process runs as root (R6).

import (
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/view/read"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	p, err := edges.WrapProc(recorder, proc.Reader{})
	if err != nil {
		panic(err) // a link that conflicts with one held is a wiring bug
	}
	spec.RegisterProcesses(p)
	run, err := edges.WrapEngineRun(proc.StartEngine, recorder, engineRunLink())
	if err != nil {
		panic(err)
	}
	cmd.RunEngine = run
	cmd.Root = proc.Elevated
	cmd.ProcFootprint = proc.Footprint
	// the view's reads of the table, as it has always made them, unrecorded
	read.Wired.Procs, read.Wired.Alive, read.Wired.Footprint, read.Wired.ProcStart = proc.ReadTable, proc.Alive, proc.Footprint, proc.When
}

// engineRunLink is the Engine's start's row: skein-engine run detached by a
// person's command where no service runs it.
func engineRunLink() edges.Link {
	return edges.Link{
		Adapter:   "proc/engine",
		Direction: "local exec and files",
		Protocol:  "process: skein-engine started detached, in a session of its own, its output added to its log",
		R9:        "closed for the command: a start that fails refuses it, not ready, saying how to start the Engine",
	}
}

// wireJobRuns hands skein job --detach and skein job wait the process table's
// two words: start a run in a session of its own, and whether a run's process
// still is the one that started.
func wireJobRuns() {
	cmd.StartJobRun = func(program string, args []string, dir string, env []string, log string) (int, string, error) {
		pid, err := proc.StartDetached(program, args, dir, env, log)
		if err != nil {
			return 0, "", err
		}
		start, _ := proc.Start(pid) //nolint:errcheck // a start that can't be read leaves wait to the pid alone
		return pid, start, nil
	}
	cmd.JobRunAlive = proc.Alive
}
