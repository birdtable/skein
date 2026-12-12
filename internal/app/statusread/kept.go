package statusread

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// KeptEvents is a fleet's events for a reader that reads the same window again
// and again as it slides, a round of the Engine's worker: it keeps the rows
// it read and asks the Engine only for those past its last one, with the
// count of the rows the Engine holds up to it. A count that differs from the
// rows kept (a row that landed behind the last one, one deleted) or none
// answered, a first read and a window that does not slide forward each read
// every row again. A read that fails is unread, as Events says it, and
// leaves what was kept as it was (R5).
type KeptEvents struct {
	Events
	mu   sync.Mutex
	held map[keptKey]kept
}

// A keptKey is one fleet's rows of one kind.
type keptKey struct{ project, kind string }

// kept is the rows of a window, oldest first, as the store orders them.
type kept struct {
	from, to time.Time
	rows     []spec.SpoolEvent
}

// Between is project's events from from to to, of every kind.
func (k *KeptEvents) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return k.OfKind(project, "", from, to)
}

// OfKind is project's rows of kind from from to to, read past the rows kept
// where it can be, and every row again where it can't.
func (k *KeptEvents) OfKind(project, kind string, from, to time.Time) (spec.SpoolRead, error) {
	from, to = from.Truncate(time.Microsecond), to.Truncate(time.Microsecond) // the store's precision
	key := keptKey{project, kind}
	k.mu.Lock()
	prev, ok := k.held[key]
	k.mu.Unlock()
	if ok && !from.Before(prev.from) && !to.Before(prev.to) {
		if got, done := k.after(key, prev, from, to); done {
			return got, nil
		}
	}
	got, err := k.Events.OfKind(project, kind, from, to)
	if err == nil && len(got.Unread) == 0 {
		k.keep(key, kept{from: from, to: to, rows: slices.Clone(got.Events)})
	}
	return got, err
}

// after is the window from from to to as prev and the rows past its last
// one make it, and whether it is: false where there is no last row, the
// read failed, or the Engine's count differs from the rows prev keeps.
func (k *KeptEvents) after(key keptKey, prev kept, from, to time.Time) (spec.SpoolRead, bool) {
	start := slices.IndexFunc(prev.rows, func(e spec.SpoolEvent) bool { return !e.TS.Before(from) })
	if start < 0 || k.Reads == nil {
		return spec.SpoolRead{}, false
	}
	held := prev.rows[start:]
	inc, ok := k.Reads(k.State).(spec.EngineEventIncrements)
	if !ok {
		return spec.SpoolRead{}, false
	}
	wait := k.Deadline
	if wait <= 0 {
		wait = everyKindDeadline
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait) //nolint:forbidigo // go.concurrency.1: bounded by wait; the EventSource port takes no context
	defer cancel()
	last := held[len(held)-1]
	type past struct {
		rows    []spec.SpoolEvent
		n       int
		counted bool
	}
	got, err := within(ctx, wait, func(ctx context.Context) (past, error) {
		rows, n, counted, err := inc.EventsAfter(ctx, key.project, key.kind, from, to, spec.EventCursor{At: last.TS, ID: last.ID})
		return past{rows, n, counted}, err
	})
	if ctx.Err() != nil {
		err = fmt.Errorf("no answer within %s", wait)
	}
	if err != nil {
		return spec.SpoolRead{Unread: []string{"skein-engine's event rows: " + err.Error()}}, true
	}
	if !got.counted || got.n != len(held) {
		return spec.SpoolRead{}, false
	}
	rows := append(slices.Clone(held), got.rows...)
	k.keep(key, kept{from: from, to: to, rows: rows})
	return spec.SpoolRead{Events: slices.Clone(rows)}, true
}

// keep holds w as key's rows.
func (k *KeptEvents) keep(key keptKey, w kept) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.held == nil {
		k.held = map[keptKey]kept{}
	}
	k.held[key] = w
}

// KeptEvents is an event source.
var _ spec.EventSource = (*KeptEvents)(nil)

// kepts is the KeptEvents of each state folder this process has read through
// WiredKept.
var kepts = struct { //nolint:gochecknoglobals // a long-lived reader's rows, kept between its rounds
	sync.Mutex
	by map[string]*KeptEvents
}{by: map[string]*KeptEvents{}}

// WiredKept is Wired for a reader that reads project's window again each
// round: through a KeptEvents of d's state folder where the build wired Events,
// and as Wired reads it otherwise.
func WiredKept(d paths.Dirs, project string, from, to time.Time) (spec.SpoolRead, error) {
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		return spec.SpoolRead{}, err
	}
	ev, ok := src.(Events)
	if !ok {
		return src.Between(project, from, to)
	}
	kepts.Lock()
	k := kepts.by[d.State]
	if k == nil {
		k = &KeptEvents{Events: ev}
		kepts.by[d.State] = k
	}
	kepts.Unlock()
	return k.Between(project, from, to)
}
