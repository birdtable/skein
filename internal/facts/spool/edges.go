package spool

// The record of the outside calls, read back: every skein.edge event the
// machine scope's spool holds in a window, as the edges they are, for
// doctor --edges.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Called is every outside call the machine scope's spool under d holds
// from since to now, with the edge events of rows (skein-engine's) beside
// them, each event once by its id, oldest first, and what of it could not
// be read: a day that would not open, its torn lines, an edge event whose
// data is not an edge. Nothing recorded is none, never an error.
func Called(d paths.Dirs, since, now time.Time, rows []Event) ([]spec.Edge, []string) {
	dir, err := MachineDir(d)
	if err != nil {
		return nil, []string{"the record: " + err.Error()}
	}
	days, err := Days(dir)
	if err != nil {
		return nil, []string{"the record: " + err.Error()}
	}
	c := calls{since: since, now: now, lined: map[string]bool{}}
	var unread []string
	for _, day := range days {
		if dayOf(day) < since.UTC().Format(time.DateOnly) {
			continue
		}
		lines, _, err := ReadFrom(day, 0)
		if err != nil {
			unread = append(unread, "the record's "+dayOf(day)+": "+err.Error())
			continue
		}
		for _, l := range lines {
			ev, err := l.Event()
			if err != nil {
				c.torn++
				continue
			}
			c.add(ev, true)
		}
	}
	for _, ev := range rows {
		c.add(ev, false)
	}
	out, torn := c.out, c.torn
	if torn > 0 {
		unread = append(unread, fmt.Sprintf("the record: %d lines are not an edge event", torn))
	}
	slices.SortStableFunc(out, func(a, b spec.Edge) int { return a.Start.Compare(b.Start) })
	return out, unread
}

// calls are the outside calls read so far from since to now: the edges, how
// many events in the window were not one, and the ids of the lines read.
type calls struct {
	since, now time.Time
	out        []spec.Edge
	torn       int
	lined      map[string]bool
}

// add takes ev, a line's where line, as a call when it is an edge event in
// the window, and a row only where no line held its id.
func (c *calls) add(ev Event, line bool) {
	if !strings.HasPrefix(ev.Kind, spec.EdgeKindPrefix) || ev.TS.Before(c.since) || ev.TS.After(c.now) || (!line && c.lined[ev.ID]) {
		return
	}
	if line && ev.ID != "" {
		c.lined[ev.ID] = true
	}
	e, ok := edgeIn(ev)
	if !ok {
		c.torn++
		return
	}
	c.out = append(c.out, e)
}

// edgeIn is ev's data as the edge it records, and false where it is none.
func edgeIn(ev Event) (spec.Edge, bool) {
	b, err := json.Marshal(ev.Data)
	if err != nil {
		return spec.Edge{}, false
	}
	var e spec.Edge
	if json.Unmarshal(b, &e) != nil || e.Adapter == "" || !e.Outcome.Valid() {
		return spec.Edge{}, false
	}
	if e.Start.IsZero() {
		e.Start = ev.TS
	}
	return e, true
}
