package observe

// The hook events: each session's last, read from
// the index, are the first word on a live session's state, since status is
// the runtime's own. They are read
// only while the index holds the spool to its end, so an event it read
// never stands for a later one it has not: then the list and the records
// say, as before.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A HookIndex is the index as the hook events are read from it.
type HookIndex struct {
	// Held is what the index holds of each spool day: its Feeder.
	Held spool.Store
	// Latest is each of sessions' last event of kinds, and whether one of
	// after's kinds came later, by session: the index's Latest, which the
	// wiring hands in (L4 reaches no store by its package).
	Latest func(ctx context.Context, sessions, kinds, after []string) (map[string]*state.HookReading, error)
	// LatestAt is each of a project's agents' last event of kinds at or
	// before a moment, from a first one on, and whether one of after's
	// came later in its session by then, by agent: the index's LatestAt.
	LatestAt func(ctx context.Context, q AtQuery, kinds, after []string) (map[string]*state.HookReading, error)
	// Feed hands the spool folders to the index before they are read, nil
	// where another reader feeds them (the view, behind its answers).
	Feed func(ctx context.Context, dirs []string, since time.Time) error
	// Rows is the project's last hook events in skein-engine's rows, which
	// stand where they are later than the index's; nil where none are read.
	Rows HookRows
}

// ErrHooksBehind is the index short of the end of a spool day.
var ErrHooksBehind = errors.New("the index has not read the hook events to their end")

// Hooks is the last hook event of each of sessions that has one, from the
// spool folders dirs from since on, and why none could be read. With no
// day of the spool from since on, none has one: the index keeps a removed
// spool's events, and they say nothing of now.
func Hooks(ctx context.Context, x HookIndex, dirs []string, since time.Time, sessions []string) (map[string]*state.HookReading, error) {
	if x.Held == nil || x.Latest == nil {
		return nil, errors.New("no index is open")
	}
	if x.Feed != nil {
		if err := x.Feed(ctx, dirs, since); err != nil {
			return nil, fmt.Errorf("the index: %w", err)
		}
	}
	days := 0
	for _, d := range dirs {
		ok, n, err := spool.AtEnd(ctx, x.Held, d, since)
		switch {
		case err != nil:
			return nil, fmt.Errorf("the index: %w", err)
		case !ok:
			return nil, ErrHooksBehind
		}
		days += n
	}
	if days == 0 {
		// no spool since: what the index kept of one gone says nothing now
		return x.sessionRows(ctx, map[string]*state.HookReading{}, sessions, since), nil
	}
	out, err := x.Latest(ctx, sessions, state.HookKinds, state.HookAfter)
	if err != nil {
		return nil, fmt.Errorf("the index: %w", err)
	}
	return x.sessionRows(ctx, out, sessions, since), nil
}

// HookOf is the reading of rds' one session in hooks, nil where there is
// not exactly one or hooks holds none for it.
func HookOf(hooks map[string]*state.HookReading, rds []spec.SessionRead) *state.HookReading {
	if len(rds) != 1 || rds[0].Err != nil {
		return nil
	}
	return hooks[rds[0].Record.SessionID]
}

// An AtQuery asks for a project's Agents as they were At, reading the
// hook events from From on.
type AtQuery struct {
	Project  string
	Agents   []string
	From, At time.Time
}

// BeforeHeld is a moment before the first the index holds the hook events
// of: what an agent did then is not there to read.
type BeforeHeld struct{ At, From time.Time }

func (e BeforeHeld) Error() string {
	return fmt.Sprintf("%s is before %s, the first moment the index holds the hook events of",
		e.At.UTC().Format(time.RFC3339), e.From.UTC().Format(time.RFC3339))
}

// HooksAt is the last hook event of each of q's agents at q.At that has
// one, from the spool folders dirs, read as Hooks reads the live ones: an
// index short of a day's end is ErrHooksBehind, never a reading of the
// lines before it, and a moment before q.From is BeforeHeld.
func HooksAt(ctx context.Context, x HookIndex, dirs []string, q AtQuery) (map[string]*state.HookReading, error) {
	if x.Held == nil || x.LatestAt == nil {
		return nil, errors.New("no index is open")
	}
	if q.At.Before(q.From) {
		return nil, BeforeHeld{At: q.At, From: q.From}
	}
	if x.Feed != nil {
		if err := x.Feed(ctx, dirs, q.From); err != nil {
			return nil, fmt.Errorf("the index: %w", err)
		}
	}
	for _, d := range dirs {
		switch ok, _, err := spool.AtEnd(ctx, x.Held, d, q.From); {
		case err != nil:
			return nil, fmt.Errorf("the index: %w", err)
		case !ok:
			return nil, ErrHooksBehind
		}
	}
	out, err := x.LatestAt(ctx, q, state.HookKinds, state.HookAfter)
	if err != nil {
		return nil, fmt.Errorf("the index: %w", err)
	}
	return x.agentRows(ctx, out, q), nil
}

// SessionsOf is every session id the records found for a roster's agents
// hold, the sessions Hooks is asked about.
func SessionsOf(found map[string][]spec.SessionRead) []string {
	var out []string
	for _, rds := range found {
		for _, rd := range rds {
			if rd.Err == nil && rd.Record.SessionID != "" {
				out = append(out, rd.Record.SessionID)
			}
		}
	}
	return out
}
