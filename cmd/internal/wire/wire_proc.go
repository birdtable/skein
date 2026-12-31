package wire

// The process table the launch check reads through spec.Processes: the
// liveness of a record's pid and the command lines of the runtime's
// program, each read recorded; the notice of a process's end, which wakes
// a worker's round; the Engine's start where no service
// runs it, each start recorded; a detached heavy job's start; whether this process runs as root (R6); and its own
// CPU time, which a worker's round reads.

import (
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/view/read"
)

func wireProc() {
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
	cmd.OwnCPU = proc.OwnCPU
	cmd.ProcessEnds = proc.WatchExits
	// skein job --detach's run, and whether it still runs
	cmd.StartJobRun, cmd.JobRunAlive = proc.StartDetached, proc.Alive
	// the view's reads of the table, as it has always made them, unrecorded
	read.Wired.Procs, read.Wired.Alive, read.Wired.Footprint, read.Wired.ProcStart = proc.ReadTable, proc.Alive, proc.Footprint, proc.When
}

// localExec is the direction of a link to a program on this machine.
const localExec = "local exec and files"

// engineRunLink is the Engine's start's row: skein-engine run detached by a
// person's command where no service runs it.
func engineRunLink() edges.Link {
	return edges.Link{
		Adapter:   "proc/engine",
		Direction: localExec,
		Protocol:  "process: skein-engine started detached, in a session of its own, its output added to its log",
		R9:        "closed for the command: a start that fails refuses it, not ready, saying how to start the Engine",
	}
}
