//go:build cgo

package store

// The events of a few kinds that a person's command and a send read every
// time, kept by the fleet's writer as they commit: a turn's start (talk),
// a guard's decision (today's refusals) and a forge call (its spend). Their
// reads are answered from memory, as the rows would answer them, and the
// rows are read once, at a fleet's first ask.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keptKinds are the kinds whose events the writer keeps.
var keptKinds = []string{"turn.start", "guard.decision", "forge.call"} //nolint:gochecknoglobals // a table, read only

// kindsReach is how far back the kept events reach: past a day, which
// today's refusals read from its midnight, and past talk's longest focus.
const kindsReach = 25 * time.Hour

// fleetKinds is one fleet's kept events of each kind, each kind's oldest
// first by time and then id, every event from from on.
type fleetKinds struct {
	events map[string][]spec.SpoolEvent
	ids    map[string]bool
	from   time.Time
	seeded bool
}

// kindsState is the kept events of each fleet the writer writes for.
type kindsState struct {
	mu     sync.Mutex
	fleets map[string]*fleetKinds
	// eventReads counts the store's reads of the events table that the kept
	// state stands for: the reads in, and the asks it could not answer.
	eventReads atomic.Int64
}

// fleet is project's kept events, made empty when it has none. k.mu is held.
func (k *kindsState) fleet(project string) *fleetKinds {
	if k.fleets == nil {
		k.fleets = map[string]*fleetKinds{}
	}
	f := k.fleets[project]
	if f == nil {
		f = &fleetKinds{events: map[string][]spec.SpoolEvent{}, ids: map[string]bool{}}
		k.fleets[project] = f
	}
	return f
}

// kept is e as the rows give it back: the keys EventPage reads, its time
// as a row holds it and its data through JSON.
func kept(e spec.SpoolEvent) spec.SpoolEvent {
	out := spec.SpoolEvent{ID: e.ID, TS: rowTime(e.TS), Project: e.Project, Machine: e.Machine, Agent: e.Agent,
		Session: e.Session, Kind: e.Kind, Src: e.Src, Native: e.Native, DataBlob: e.DataBlob}
	if len(e.Data) > 0 {
		if b, err := json.Marshal(e.Data); err == nil && json.Unmarshal(b, &out.Data) != nil {
			out.Data = nil
		}
	}
	return out
}

// keep puts e among its kind's events in their order, once.
func (f *fleetKinds) keep(e spec.SpoolEvent) {
	if f.ids[e.ID] || (f.seeded && e.TS.Before(f.from)) {
		return
	}
	f.ids[e.ID] = true
	list := f.events[e.Kind]
	i, _ := slices.BinarySearchFunc(list, e, func(h, e spec.SpoolEvent) int {
		if h.TS.Before(e.TS) || (h.TS.Equal(e.TS) && h.ID < e.ID) {
			return -1
		}
		return 1
	})
	f.events[e.Kind] = slices.Insert(list, i, e)
}

// prune drops what is older than from, which the kept events then reach
// back to.
func (f *fleetKinds) prune(from time.Time) {
	for k, list := range f.events {
		i := 0
		for i < len(list) && list[i].TS.Before(from) {
			delete(f.ids, list[i].ID)
			i++
		}
		f.events[k] = slices.Clone(list[i:])
	}
	f.from = from
}

// given takes in e, an event whose row is written, where its kind is kept.
func (k *kindsState) given(e spec.SpoolEvent) {
	if e.Project == "" || !slices.Contains(keptKinds, e.Kind) {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.fleet(e.Project).keep(kept(e))
}

// keptOfKind is project's events of kind from from to to, inclusive, oldest
// first, and whether the kept events hold them: kind is kept and from is
// within their reach. The rows are read in at a fleet's first ask.
func (w *Writer) keptOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, bool, error) {
	if !slices.Contains(keptKinds, kind) {
		return nil, false, nil
	}
	now := time.Now()
	if err := w.seedKinds(ctx, project, now); err != nil {
		return nil, false, err
	}
	k := &w.kinds
	k.mu.Lock()
	defer k.mu.Unlock()
	f := k.fleet(project)
	if reach := rowTime(now.Add(-kindsReach)); reach.Sub(f.from) > hookPrune {
		f.prune(reach)
	}
	from, to = rowTime(from), rowTime(to)
	if from.Before(f.from) {
		return nil, false, nil
	}
	var out []spec.SpoolEvent
	for _, e := range f.events[kind] {
		if !e.TS.Before(from) && !e.TS.After(to) {
			out = append(out, e)
		}
	}
	return out, true, nil
}

// seedKinds reads project's events of the kept kinds from kindsReach before
// now into the kept events, once. An event written while they are read is
// given as well, and kept once.
func (w *Writer) seedKinds(ctx context.Context, project string, now time.Time) error {
	k := &w.kinds
	k.mu.Lock()
	seeded := k.fleet(project).seeded
	k.mu.Unlock()
	if seeded {
		return nil
	}
	from := rowTime(now.Add(-kindsReach))
	var all []spec.SpoolEvent
	for _, kind := range keptKinds {
		got, err := pagesOf(ctx, w.rowPage, project, kind, from, now.Add(time.Hour))
		if err != nil {
			return err
		}
		all = append(all, got...)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	f := k.fleet(project)
	if f.seeded {
		return nil
	}
	for _, e := range all {
		f.keep(e)
	}
	f.prune(from)
	f.seeded = true
	return nil
}

// keptPage is EventPage's page from the kept events, and whether they hold
// it: the events after after, up to a page's rows and bytes.
func (w *Writer) keptPage(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, bool, error) {
	all, ok, err := w.keptOfKind(ctx, project, kind, from, to)
	if err != nil || !ok {
		return nil, false, ok, err
	}
	if after != nil {
		at := rowTime(after.At)
		all = slices.DeleteFunc(all, func(e spec.SpoolEvent) bool {
			return !e.TS.After(at) && (!e.TS.Equal(at) || e.ID <= after.ID)
		})
	}
	var out []spec.SpoolEvent
	size := 0
	for _, e := range all {
		line, err := json.Marshal(e)
		if err != nil {
			return nil, false, true, fmt.Errorf("the size of the event %s: %w", e.ID, err)
		}
		size += len(line) + 1
		if len(out) == eventPageRows || len(out) > 0 && size > spec.EventPageBytes {
			return out, true, true, nil
		}
		out = append(out, e)
	}
	return out, false, true, nil
}

// keptHeld is EventsHeld from the kept events, and whether they hold it.
func (w *Writer) keptHeld(ctx context.Context, project, kind string, from, to time.Time, after spec.EventCursor) (int, bool, error) {
	all, ok, err := w.keptOfKind(ctx, project, kind, from, to)
	if err != nil || !ok {
		return 0, ok, err
	}
	at := rowTime(after.At)
	n := 0
	for _, e := range all {
		if e.TS.Before(at) || (e.TS.Equal(at) && e.ID <= after.ID) {
			n++
		}
	}
	return n, true, nil
}
