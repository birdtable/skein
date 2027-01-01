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
// it read, split by agent, one copy of each, and asks the Engine only for
// those past its last one, with the count of the rows the Engine holds up to
// it. A count that differs from the rows kept (a row that landed behind the
// last one, one deleted) or none answered, a first read and a window that
// does not slide forward each read every row again. A read that fails is
// unread, as Events says it, and leaves what was kept as it was (R5).
//
// Rows, where set, are the rows of the process that holds the databases, read
// with no socket between, in place of what Reads gives.
//
// Pare, where set, is applied to each row as it is kept, so a reader that
// reads only some of a row's data keeps only those: the window is most of a
// busy fleet's live heap, and a row's data is most of the row.
type KeptEvents struct {
	Events
	Rows  WindowRows
	Pare  func(spec.SpoolEvent) spec.SpoolEvent
	mu    sync.Mutex
	held  map[string]kept // by project
	keeps uint64          // the keeps so far, which numbers each
}

// WindowRows are a fleet's event rows as a kept window is read from them: a
// first time in pages, and past its last row from then on. A fleet with no
// database has none, which is no error.
type WindowRows interface {
	spec.EngineEventPages
	spec.EngineEventIncrements
}

// kept is the rows of a window by agent, each agent's oldest first as the
// store orders them, and the window's last row. keep numbers it, so a read
// that extends it knows whether another read kept the project since. The rows
// up to last are counted from counted, the window's start when a row last came,
// and gone is how many of them the window has slid past since: while no row
// comes the count is asked for in the same words, which its holder can answer.
type kept struct {
	from, to time.Time
	counted  time.Time
	gone     int
	last     spec.EventCursor
	keep     uint64
	by       map[string][]spec.SpoolEvent
}

// A Split is a window's events by agent, each agent's oldest first and cut
// to its length, so a reader's append never reaches the rows kept; and what
// could not be read, as a spec.SpoolRead says it.
type Split struct {
	ByAgent        map[string][]spec.SpoolEvent
	Unread, Behind []string
}

// SplitByAgent is events, a window oldest first, by agent, each agent's in
// the window's order: a copy of each row, so the window's own slice is not
// kept.
func SplitByAgent(events []spec.SpoolEvent) map[string][]spec.SpoolEvent {
	n := map[string]int{}
	for _, e := range events {
		n[e.Agent]++
	}
	out := make(map[string][]spec.SpoolEvent, len(n))
	for _, e := range events {
		rows, ok := out[e.Agent]
		if !ok {
			rows = make([]spec.SpoolEvent, 0, n[e.Agent])
		}
		out[e.Agent] = append(rows, e)
	}
	return out
}

// Split is project's events from from to to, of every kind, by agent: read
// past the rows kept where it can be, and every row again where it can't.
func (k *KeptEvents) Split(project string, from, to time.Time) (Split, error) {
	from, to = from.Truncate(time.Microsecond), to.Truncate(time.Microsecond) // the store's precision
	k.mu.Lock()
	prev, ok := k.held[project]
	k.mu.Unlock()
	if ok && !from.Before(prev.from) && !to.Before(prev.to) {
		if got, done := k.after(project, prev, from, to); done {
			return got, nil
		}
	}
	w, got, err := k.first(project, from, to)
	if err != nil || len(got.Unread) > 0 {
		return Split{Unread: got.Unread, Behind: got.Behind}, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return Split{ByAgent: k.keep(project, w), Behind: got.Behind}, nil
}

// reads is what the window is read from, nil where nothing is.
func (k *KeptEvents) reads() any {
	switch {
	case k.Rows != nil:
		return k.Rows
	case k.Reads != nil:
		return k.Reads(k.State)
	}
	return nil
}

// first is the window from from to to read whole, by agent. Where the Engine's
// reads hand it a page at a time each row goes into its agent's rows as its
// page decodes, so the window is held once; where they do not, it is
// OfKind's one slice split by agent, a second copy of every row.
func (k *KeptEvents) first(project string, from, to time.Time) (kept, spec.SpoolRead, error) {
	w := kept{from: from, to: to, counted: from}
	pages, ok := k.reads().(spec.EngineEventPages)
	if !ok {
		got, err := k.OfKind(project, "", from, to)
		if err == nil && len(got.Unread) == 0 {
			w.by = SplitByAgent(got.Events)
			k.pareAll(w.by)
			if n := len(got.Events); n > 0 {
				w.last = cursorOf(got.Events[n-1])
			}
		}
		return w, got, err
	}
	wait := k.Deadline
	if wait <= 0 {
		wait = everyKindDeadline
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait) //nolint:forbidigo // go.concurrency.1: bounded by wait; the EventSource port takes no context
	defer cancel()
	if k.Rows == nil && !asked(ctx, k.List, k.State, project) {
		return w, spec.SpoolRead{}, nil
	}
	// the read runs in its own goroutine, which may outlive a deadline: it
	// writes into by and last, which an answer too late never reads
	by := map[string][]spec.SpoolEvent{}
	var last spec.EventCursor
	_, err := within(ctx, wait, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, pages.EventsEach(ctx, project, "", from, to, func(page []spec.SpoolEvent) error {
			for _, e := range page {
				by[e.Agent] = append(by[e.Agent], k.pare(e))
			}
			if n := len(page); n > 0 {
				last = cursorOf(page[n-1])
			}
			return nil
		})
	})
	if ctx.Err() != nil {
		err = fmt.Errorf("no answer within %s", wait)
	}
	if err != nil {
		return w, spec.SpoolRead{Unread: []string{spec.EngineTitle + "'s event rows: " + err.Error()}}, nil
	}
	w.by, w.last = by, last
	return w, spec.SpoolRead{}, nil
}

// after is the window from from to to as prev and the rows past its last
// one make it, and whether it is: false where prev keeps no row in it, the
// Engine reads no cursor, or its count differs from the rows prev counted.
func (k *KeptEvents) after(project string, prev kept, from, to time.Time) (Split, bool) {
	held := 0
	for _, rows := range prev.by {
		i := firstFrom(rows, from)
		held, prev.gone = held+len(rows)-i, prev.gone+i
	}
	inc, ok := k.reads().(spec.EngineEventIncrements)
	if held == 0 || !ok {
		return Split{}, false
	}
	wait := k.Deadline
	if wait <= 0 {
		wait = everyKindDeadline
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait) //nolint:forbidigo // go.concurrency.1: bounded by wait; the EventSource port takes no context
	defer cancel()
	type past struct {
		rows    []spec.SpoolEvent
		n       int
		counted bool
	}
	got, err := within(ctx, wait, func(ctx context.Context) (past, error) {
		rows, n, counted, err := inc.EventsAfter(ctx, project, "", prev.counted, to, prev.last)
		return past{rows, n, counted}, err
	})
	if ctx.Err() != nil {
		err = fmt.Errorf("no answer within %s", wait)
	}
	if err != nil {
		return Split{Unread: []string{spec.EngineTitle + "'s event rows: " + err.Error()}}, true
	}
	if !got.counted || got.n != held+prev.gone {
		return Split{}, false
	}
	return Split{ByAgent: k.extend(project, prev, from, to, got.rows)}, true
}

// extend keeps prev's rows from from, with past after them, as project's
// window, and is that window by agent. The rows past go into the room after
// each agent's kept rows, which no reader was handed: each reader's rows end
// where its window's do, so a later round's rows are never in an earlier
// one's. Where another read kept project since prev, the rows are a copy.
func (k *KeptEvents) extend(project string, prev kept, from, to time.Time, past []spec.SpoolEvent) map[string][]spec.SpoolEvent {
	k.mu.Lock()
	defer k.mu.Unlock()
	inPlace := k.held[project].keep == prev.keep
	w := kept{from: from, to: to, counted: prev.counted, gone: prev.gone, last: prev.last, by: make(map[string][]spec.SpoolEvent, len(prev.by))}
	for agent, rows := range prev.by {
		rows = rows[firstFrom(rows, from):]
		if len(rows) == 0 {
			continue
		}
		if !inPlace {
			rows = slices.Clone(rows)
		}
		w.by[agent] = rows
	}
	more := map[string]int{}
	for _, e := range past {
		more[e.Agent]++
	}
	for agent, n := range more {
		w.by[agent] = roomFor(w.by[agent], n)
	}
	for _, e := range past {
		w.by[e.Agent] = append(w.by[e.Agent], k.pare(e))
	}
	if n := len(past); n > 0 {
		w.last, w.counted, w.gone = cursorOf(past[n-1]), from, 0
	}
	return k.keep(project, w)
}

// roomFor is rows with room for n more, in the array they are in where it has
// it and else in one of an eighth more than they need. append itself adds a
// quarter and 192 rows to a slice this long, over 40 % of a day of 1,000 rows,
// and the rows are most of what a busy fleet's Engine keeps.
func roomFor(rows []spec.SpoolEvent, n int) []spec.SpoolEvent {
	need := len(rows) + n
	if need <= cap(rows) {
		return rows
	}
	return append(make([]spec.SpoolEvent, 0, need+need/8), rows...)
}

// pare is e as k keeps it.
func (k *KeptEvents) pare(e spec.SpoolEvent) spec.SpoolEvent {
	if k.Pare == nil {
		return e
	}
	return k.Pare(e)
}

// pareAll pares every row of by in place.
func (k *KeptEvents) pareAll(by map[string][]spec.SpoolEvent) {
	if k.Pare == nil {
		return
	}
	for _, rows := range by {
		for i := range rows {
			rows[i] = k.Pare(rows[i])
		}
	}
}

// keep holds w as project's window, numbered past every keep before it,
// and is its rows by agent, each cut to its length. k.mu is held.
func (k *KeptEvents) keep(project string, w kept) map[string][]spec.SpoolEvent {
	if k.held == nil {
		k.held = map[string]kept{}
	}
	k.keeps++
	w.keep = k.keeps
	k.held[project] = w
	out := make(map[string][]spec.SpoolEvent, len(w.by))
	for agent, rows := range w.by {
		out[agent] = slices.Clip(rows)
	}
	return out
}

// firstFrom is the index of rows' first row at or after from, len(rows)
// where none is.
func firstFrom(rows []spec.SpoolEvent, from time.Time) int {
	i, _ := slices.BinarySearchFunc(rows, from, func(e spec.SpoolEvent, t time.Time) int {
		if e.TS.Before(t) {
			return -1
		}
		return 1
	})
	return i
}

// cursorOf is the cursor at e.
func cursorOf(e spec.SpoolEvent) spec.EventCursor { return spec.EventCursor{At: e.TS, ID: e.ID} }

// kepts is the KeptEvents of each state folder this process has read through
// WiredSplit.
var kepts = struct { //nolint:gochecknoglobals // a long-lived reader's rows, kept between its rounds
	sync.Mutex
	by map[string]*KeptEvents
}{by: map[string]*KeptEvents{}}

// WiredSplit is project's events from from to to by agent, for a reader
// that reads the window again each round: through a KeptEvents of d's
// state folder where the build wired Events or, in the Engine's own process,
// WindowRows, and as Wired reads it, split, otherwise. pare is the
// KeptEvents' Pare, taken where the folder's is first made: one reader reads
// each state folder's window. ForgetSplit lets a project's go.
func WiredSplit(d paths.Dirs, project string, from, to time.Time, pare func(spec.SpoolEvent) spec.SpoolEvent) (Split, error) {
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		return Split{}, err
	}
	if k := keptOf(d.State, src, pare); k != nil {
		return k.Split(project, from, to)
	}
	got, err := src.Between(project, from, to)
	return Split{ByAgent: SplitByAgent(got.Events), Unread: got.Unread, Behind: got.Behind}, err
}

// keptOf is state's KeptEvents over src, made where there is none, and nil
// where src can't be kept. Rows kept from another WindowRows than src are
// another Engine's, and are let go.
func keptOf(state string, src spec.EventSource, pare func(spec.SpoolEvent) spec.SpoolEvent) *KeptEvents {
	kepts.Lock()
	defer kepts.Unlock()
	k := kepts.by[state]
	switch src := src.(type) {
	case Events:
		if k == nil {
			k = &KeptEvents{Events: src, Pare: pare}
		}
	case WindowRows:
		if k == nil || k.Rows != src {
			k = &KeptEvents{State: state, Rows: src, Pare: pare}
		}
	default:
		return nil
	}
	kepts.by[state] = k
	return k
}

// ForgetSplit lets go of the rows WiredSplit kept of project under d, once
// its loop has ended: a big fleet's day is tens of megabytes, and the next
// loop reads it whole again.
func ForgetSplit(d paths.Dirs, project string) {
	kepts.Lock()
	k := kepts.by[d.State]
	kepts.Unlock()
	if k == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.held, project)
}
