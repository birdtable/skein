package proc

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// StartOf is how the system names when pid started (Start). A variable so
// the tests can stand in for the machine.
var StartOf = Start

// Alive is whether pid is still the process that started at start, a
// spec.Liveness. A pid can be taken by another process once the session
// ends, so the start time is checked too.
func Alive(pid int, start string) spec.Tri {
	got, err := StartOf(pid)
	switch {
	case errors.Is(err, ErrGone):
		return spec.No
	case err != nil:
		return spec.Unread
	case start == "":
		// Nothing to compare: a live pid is the most the record lets us say.
		return spec.Yes
	case spec.SameProcStart(got, start):
		return spec.Yes
	}
	return spec.No
}

// Reader is the spec.Processes slot, filled from this machine's table.
type Reader struct{}

var _ spec.Processes = Reader{}

// ReadTable is ReadTable.
func (Reader) ReadTable() (spec.ProcTable, error) { return ReadTable() }

// Alive is Alive.
func (Reader) Alive(pid int, start string) spec.Tri { return Alive(pid, start) }

var _ spec.ArgsReader = Reader{}

// Args is Args.
func (Reader) Args(ctx context.Context, program string) ([]spec.ProcArgs, error) {
	return Args(ctx, program)
}

// Tree is root and every process below it, from one read of the table.
func (Reader) Tree(root int) ([]spec.Proc, error) {
	t, err := ReadTable()
	if err != nil {
		return nil, err
	}
	return t.Tree(root), nil
}
