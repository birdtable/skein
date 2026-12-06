package edges

import (
	"context"
	"errors"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ReasonUnread is the reason code of a liveness the process table could
// not answer: Alive's Unread, which is never No.
const ReasonUnread = "unread"

// WrapProc is p with every read of the process table recorded through r:
// a table read, a liveness check and a tree read each append one
// skein.edge.proc.<op> event, a failed one with its reason code.
// A liveness check that answers Unread is recorded as failed, with
// the reason unread, and still returns Unread. p is registered among the
// adapters linked, as proc. The wrapper holds no state of its own and
// changes no argument and no result: what p returns is what it returns.
func WrapProc(r *Recorder, p spec.Processes) (spec.Processes, error) {
	if err := Register(Link{Adapter: "proc", Direction: localExecAndFiles, Protocol: "process table read",
		R9: "open: an unreadable table is unknown, never idle (R5)"}); err != nil {
		return nil, err
	}
	return &procEdge{r: r, p: p}, nil
}

// procEdge is a process table whose reads are recorded.
type procEdge struct {
	r *Recorder
	p spec.Processes
}

// unreadError is a liveness the table could not answer, for the record
// only: the caller gets the Unread itself.
type unreadError struct{}

func (unreadError) Error() string { return "the process table could not say" }

// Reason is unread, the code the Recorder writes for it.
func (unreadError) Reason() string { return ReasonUnread }

// Unwrap is the process table underneath.
func (w *procEdge) Unwrap() spec.Processes { return w.p }

// ReadTable records the read of the whole table.
func (w *procEdge) ReadTable() (spec.ProcTable, error) {
	var t spec.ProcTable
	err := w.r.Call("proc", "table", "", func() (Sent, error) {
		var err error
		t, err = w.p.ReadTable()
		return Sent{}, err
	})
	return t, err
}

// Alive records the liveness check of pid, its target the pid.
func (w *procEdge) Alive(pid int, start string) spec.Tri {
	var is spec.Tri
	_ = w.r.Call("proc", "alive", strconv.Itoa(pid), func() (Sent, error) {
		is = w.p.Alive(pid, start)
		if is == spec.Unread {
			return Sent{}, unreadError{}
		}
		return Sent{}, nil
	})
	return is
}

// Tree records the read of root's tree, its target the root's pid.
func (w *procEdge) Tree(root int) ([]spec.Proc, error) {
	var tree []spec.Proc
	err := w.r.Call("proc", "tree", strconv.Itoa(root), func() (Sent, error) {
		var err error
		tree, err = w.p.Tree(root)
		return Sent{}, err
	})
	return tree, err
}

// Args records the read of program's command lines, its target the
// program, and none of what they hold. A table underneath
// that reads no command lines is an error, never none.
func (w *procEdge) Args(ctx context.Context, program string) ([]spec.ProcArgs, error) {
	var got []spec.ProcArgs
	err := w.r.Call("proc", "args", program, func() (Sent, error) {
		a, ok := w.p.(spec.ArgsReader)
		if !ok {
			return Sent{}, errors.New("this process table reads no command lines")
		}
		var err error
		got, err = a.Args(ctx, program)
		return Sent{}, err
	})
	return got, err
}
