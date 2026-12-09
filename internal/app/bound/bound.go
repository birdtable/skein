// Package bound is an agent's session binding for the surfaces: the hook,
// the commands and the view read and write it here. The binding is a row of
// its fleet's database, the bindings table, which skein-engine keeps: a
// program reaches it through the rows it wires (Use), the skein program
// over the Engine's socket and skein-engine through the fleet's one writer.
// With none wired, or an Engine that does not answer, a binding is unread,
// never none (R5).
package bound

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Binding is which session an agent is: a row of its fleet's bindings.
type Binding = spec.Binding

// Who chose a session's home (Binding.AccountBy, SKEIN_ACCOUNT_BY).
const (
	AccountByCommand = spec.AccountByCommand
	AccountByRoster  = spec.AccountByRoster
)

// The binding's sources that are skein's, where SessionStart's are the
// runtime's. A session adopt --closed bound ended, found by its transcript:
// no process runs it, so it is a declared agent like any other, and its next
// start resumes the transcript the binding names.
const (
	SourceAdopt       = "adopt"
	SourceAdoptClosed = "adopt-closed"
)

// Schema is the shape this build reads and writes.
const Schema = 2

// ErrNone is an agent whose binding is not there: read, and empty.
var ErrNone = spec.ErrNoBinding

// Rows is a program's way to the bindings of the fleets under a state
// folder.
type Rows func(state string) (spec.BindingRows, error)

var wired atomic.Pointer[Rows] //nolint:gochecknoglobals // wired once at start, as the inbox's store is

// Use wires r as the program's bindings.
func Use(r Rows) { wired.Store(&r) }

// errUnwired is every call of a program that wired no bindings.
var errUnwired = errors.New("the bindings have no store: the program wired none (bound.Use)")

// errNoState is a Dirs with no state folder.
var errNoState = errors.New("skein's state folder is not known")

// wait is how long one read or write of a binding waits for its answer.
const wait = 2 * time.Second

// rows is the bindings under d's state folder, or why there are none.
func rows(d paths.Dirs) (spec.BindingRows, error) {
	if d.State == "" {
		return nil, errNoState
	}
	r := wired.Load()
	if r == nil {
		return nil, errUnwired
	}
	return (*r)(d.State)
}

// Read is the agent's binding under d's state folder: ErrNone when it has
// none, as in a state folder where no Engine has ever run, so nothing was
// ever bound; any other failure is unread, the agent unknown, never not
// started.
func Read(d paths.Dirs, project, agent string) (Binding, error) {
	r, err := rows(d)
	if err != nil {
		return Binding{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait) //nolint:forbidigo // go.concurrency.1: bounded by wait; bound's callers hand in no context
	defer cancel()
	b, err := r.Binding(ctx, project, agent)
	if errors.Is(err, spec.ErrEngineNeverRan) {
		return Binding{}, ErrNone
	}
	return b, err
}

// Write keeps b in place of its agent's binding. A binding that says no
// time was bound now.
func Write(d paths.Dirs, b Binding) error {
	r, err := rows(d)
	if err != nil {
		return err
	}
	if b.At.IsZero() {
		b.At = time.Now().UTC()
	}
	b.Schema = Schema
	ctx, cancel := context.WithTimeout(context.Background(), wait) //nolint:forbidigo // go.concurrency.1: bounded by wait; bound's callers hand in no context
	defer cancel()
	return r.PutBinding(ctx, b)
}

// ClearAccountBy rewrites a binding whose home a command chose to say the
// roster chose it, for a stop that completed: the command's override covers
// the starts until each agent is stopped. Any other binding, and an agent
// with none, is left as it is. A park or an idle sleep does not call it, and
// the binding is never deleted, since a resume reads it.
func ClearAccountBy(d paths.Dirs, project, agent string) error {
	b, err := Read(d, project, agent)
	if errors.Is(err, ErrNone) || (err == nil && b.AccountBy != AccountByCommand) {
		return nil
	}
	if err != nil {
		return err
	}
	b.AccountBy = AccountByRoster
	return Write(d, b)
}

// RenameAgent moves an agent's state folder (its scratch and its wake
// file) to its new name, gives it its binding, and moves the notes held for
// it. A name with no folder and no binding is nothing to do, and a new name
// that has either is refused.
func RenameAgent(d paths.Dirs, project, old, newName string) error {
	from, err := d.Agent(project, old)
	if err != nil {
		return err
	}
	to, err := d.Agent(project, newName)
	if err != nil {
		return err
	}
	r, err := rows(d)
	if err != nil {
		return err
	}
	if err := agentdir.Move(from, to); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait) //nolint:forbidigo // go.concurrency.1: bounded by wait; bound's callers hand in no context
	defer cancel()
	if err := r.MoveBinding(ctx, project, old, newName); err != nil {
		return fmt.Errorf("its folder moved, and its binding did not: %w", err)
	}
	if _, err := inbox.Move(d, project, old, newName); err != nil {
		return fmt.Errorf("its folder moved, and the notes held for %s did not: %w", old, err)
	}
	return nil
}

// Cleared is whether agent's last SessionStart was a /clear, which minted a
// new session; a binding that cannot be read says no.
func Cleared(d paths.Dirs, project, agent string) bool {
	b, err := Read(d, project, agent)
	return err == nil && b.Source == "clear"
}
