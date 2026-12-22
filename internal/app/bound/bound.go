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
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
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

// wait is how long one read of a binding waits for its answer; a write
// waits spec.EngineWriteWait, as the first write to a fleet makes its
// database.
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
func Read(ctx context.Context, d paths.Dirs, project, agent string) (Binding, error) {
	if c, ok := ctx.Value(cacheKey{}).(*Cache); ok && c.project == project && c.d.State == d.State {
		return c.Read(ctx, agent)
	}
	r, err := rows(d)
	if err != nil {
		return Binding{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	b, err := r.Binding(ctx, project, agent)
	if errors.Is(err, spec.ErrEngineNeverRan) {
		return Binding{}, ErrNone
	}
	return b, err
}

// errNoList is rows that cannot list a fleet's bindings.
var errNoList = errors.New("the bindings have no list: the rows wired answer one agent a call")

// Cache is a fleet's bindings read once, in one call, for the reads of one
// round: Read answers each agent from it, and a list that cannot be read
// leaves every agent's binding unread, never none (R5).
type Cache struct {
	d       paths.Dirs
	project string
	once    sync.Once
	by      map[string]Binding
	err     error
}

// NewCache is a cache of project's bindings under d's state folder, read on
// its first Read.
func NewCache(d paths.Dirs, project string) *Cache { return &Cache{d: d, project: project} }

// Read is agent's binding, as the package's Read answers it: ErrNone where
// the fleet has none for it, and any other failure unread.
func (c *Cache) Read(ctx context.Context, agent string) (Binding, error) {
	c.once.Do(func() { c.by, c.err = list(ctx, c.d, c.project) })
	if c.err != nil {
		return Binding{}, c.err
	}
	b, ok := c.by[agent]
	if !ok {
		return Binding{}, ErrNone
	}
	return b, nil
}

type cacheKey struct{}

// WithCache is ctx with c, which the package's Read answers from where it is
// asked for c's fleet.
func WithCache(ctx context.Context, c *Cache) context.Context {
	return context.WithValue(ctx, cacheKey{}, c)
}

// Cached is ctx with a cache of project's bindings under d's state folder,
// or ctx itself where it holds one already: the reads made with it ask the
// Engine once.
func Cached(ctx context.Context, d paths.Dirs, project string) context.Context {
	if c, ok := ctx.Value(cacheKey{}).(*Cache); ok && c.project == project && c.d.State == d.State {
		return ctx
	}
	return WithCache(ctx, NewCache(d, project))
}

// list is every binding of project under d's state folder, by agent, in one
// call: an agent with no row is not in it, and where no Engine has ever run
// it is empty.
func list(ctx context.Context, d paths.Dirs, project string) (map[string]Binding, error) {
	r, err := rows(d)
	if err != nil {
		return nil, err
	}
	l, ok := r.(spec.BindingLister)
	if !ok {
		return nil, errNoList
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	got, err := l.Bindings(ctx, project)
	if errors.Is(err, spec.ErrEngineNeverRan) {
		return map[string]Binding{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string]Binding, len(got))
	for _, b := range got {
		out[b.Agent] = b
	}
	return out, nil
}

// Write keeps b in place of its agent's binding. A binding that says no
// time was bound now. It is an act of ctx's step: a step that was left binds
// nothing.
func Write(ctx context.Context, d paths.Dirs, b Binding) error {
	r, err := rows(d)
	if err != nil {
		return err
	}
	if b.At.IsZero() {
		b.At = time.Now().UTC()
	}
	b.Schema = Schema
	ctx, cancel := context.WithTimeout(ctx, spec.EngineWriteWait)
	defer cancel()
	return step.Act(ctx, func(ctx context.Context) error { return r.PutBinding(ctx, b) })
}

// ClearAccountBy rewrites a binding whose home a command chose to say the
// roster chose it, for a stop that completed: the command's override covers
// the starts until each agent is stopped. Any other binding, and an agent
// with none, is left as it is. A park or an idle sleep does not call it, and
// the binding is never deleted, since a resume reads it.
func ClearAccountBy(ctx context.Context, d paths.Dirs, project, agent string) error {
	b, err := Read(ctx, d, project, agent)
	if errors.Is(err, ErrNone) || (err == nil && b.AccountBy != AccountByCommand) {
		return nil
	}
	if err != nil {
		return err
	}
	b.AccountBy = AccountByRoster
	return Write(ctx, d, b)
}

// RenameAgent moves an agent's state folder (its scratch and its wake
// file) to its new name, gives it its binding, and moves the notes held for
// it. A name with no folder and no binding is nothing to do, and a new name
// that has either is refused.
func RenameAgent(ctx context.Context, d paths.Dirs, project, old, newName string) error {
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
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	if err := r.MoveBinding(ctx, project, old, newName); err != nil {
		return fmt.Errorf("its folder moved, and its binding did not: %w", err)
	}
	if _, err := inbox.Move(ctx, d, project, old, newName); err != nil {
		return fmt.Errorf("its folder moved, and the notes held for %s did not: %w", old, err)
	}
	return nil
}

// Cleared is whether agent's last SessionStart was a /clear, which minted a
// new session; a binding that cannot be read says no.
func Cleared(ctx context.Context, d paths.Dirs, project, agent string) bool {
	b, err := Read(ctx, d, project, agent)
	return err == nil && b.Source == "clear"
}
