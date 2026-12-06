package edges

// The record of the outside calls, read back: every skein.edge event the
// Recorder appended to the machine scope's spool in a window, as the edges
// they are, for doctor --edges (#2509).

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Called is every outside call the machine scope's spool under d holds
// from since to now, oldest first, and what of it could not be read: a day
// that would not open, its torn lines, an edge event whose data is not an
// edge. Nothing recorded is none, never an error.
func Called(d paths.Dirs, since, now time.Time) ([]spec.Edge, []string) {
	dir, err := spool.MachineDir(d)
	if err != nil {
		return nil, []string{"the record: " + err.Error()}
	}
	days, err := spool.Days(dir)
	if err != nil {
		return nil, []string{"the record: " + err.Error()}
	}
	var out []spec.Edge
	var unread []string
	torn := 0
	for _, day := range days {
		if dayOf(day) < since.UTC().Format(time.DateOnly) {
			continue
		}
		lines, _, err := spool.ReadFrom(day, 0)
		if err != nil {
			unread = append(unread, "the record's "+dayOf(day)+": "+err.Error())
			continue
		}
		for _, l := range lines {
			ev, err := l.Event()
			if err != nil {
				torn++
				continue
			}
			if !strings.HasPrefix(ev.Kind, spec.EdgeKindPrefix) || ev.TS.Before(since) || ev.TS.After(now) {
				continue
			}
			e, ok := edgeIn(ev)
			if !ok {
				torn++
				continue
			}
			out = append(out, e)
		}
	}
	if torn > 0 {
		unread = append(unread, fmt.Sprintf("the record: %d lines are not an edge event", torn))
	}
	slices.SortStableFunc(out, func(a, b spec.Edge) int { return a.Start.Compare(b.Start) })
	return out, unread
}

// edgeIn is ev's data as the edge it records, and false where it is none.
func edgeIn(ev spool.Event) (spec.Edge, bool) {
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

// dayOf is a day file's date.
func dayOf(path string) string {
	return strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".gz"), ".jsonl")
}
