package main

// The process table the launch check reads through spec.Processes: the
// liveness of a record's pid and the command lines of the runtime's program
// (#3594, #3595), each read recorded.

import (
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	p, err := edges.WrapProc(recorder, proc.Reader{})
	if err != nil {
		panic(err) // a link that conflicts with one held is a wiring bug
	}
	spec.RegisterProcesses(p)
}
