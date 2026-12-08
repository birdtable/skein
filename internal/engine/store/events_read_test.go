//go:build cgo

package store

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The read answers one fleet's rows of one kind inside the span, its ends
// included, oldest first, each with its agent and its data; another kind,
// another fleet's row and a row outside the span are left out.
//
// What it costs when this fails: status and report count refusals that are
// another day's or another fleet's, or count none.
func TestTheEventsOfAKindAreReadBackOverTheirSpan(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	at := at0(t)
	row := func(id, project, kind string, ts time.Time) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, TS: ts, Project: project, Agent: "hub", Kind: kind, Src: "hook",
			Data: map[string]any{"rule": "no-push"}}
	}
	for _, e := range []spec.SpoolEvent{
		row("later", "acme", "guard.decision", at.Add(time.Hour)),
		row("first", "acme", "guard.decision", at),
		row("before", "acme", "guard.decision", at.Add(-time.Second)),
		row("after", "acme", "guard.decision", at.Add(2*time.Hour)),
		row("stop", "acme", "stop", at),
		row("theirs", "tidy", "guard.decision", at),
	} {
		if err := w.PutEvent(t.Context(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.EventsOfKind(t.Context(), "acme", "guard.decision", at, at.Add(time.Hour))
	if err != nil || len(got) != 2 || got[0].ID != "first" || got[1].ID != "later" {
		t.Fatalf("read %+v, %v: want first, then later", got, err)
	}
	if e := got[0]; e.Agent != "hub" || e.Str("rule") != "no-push" || !e.TS.Equal(at) || e.Project != "acme" {
		t.Errorf("the row reads back as %+v", e)
	}
	all, err := w.EventsOfKind(t.Context(), "acme", "", at, at.Add(time.Hour))
	if err != nil || len(all) != 3 {
		t.Errorf("every kind read %+v, %v: want first, stop and later", all, err)
	}
}

// What it costs when this fails: a fleet with a busy day's events reads
// back as part of them, or as none.
func TestEventsPastOnePageAreReadOnceEach(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	at := at0(t)
	const rows = 400 // 4 KiB each: more than one page, and than 1 MiB
	for i := range rows {
		// several to one time, so a page ends between rows of one time
		e := spec.SpoolEvent{V: 1, ID: fmt.Sprintf("e%03d", i), TS: at.Add(time.Duration(i/7) * time.Microsecond),
			Project: "acme", Kind: "stop", Src: "hook", Data: map[string]any{"text": strings.Repeat("x", 4<<10)}}
		if err := w.PutEvent(t.Context(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	var ids []string
	var after *spec.EventCursor
	for pages := 1; ; pages++ {
		got, more, err := w.EventPage(t.Context(), "acme", "", at, at.Add(time.Hour), after)
		if err != nil || len(got) == 0 {
			t.Fatalf("page %d: %d rows, %v", pages, len(got), err)
		}
		if b, err := json.Marshal(got); err != nil || len(b) > spec.EventPageBytes+2 {
			t.Fatalf("page %d holds %d bytes, past %d: %v", pages, len(b), spec.EventPageBytes, err)
		}
		for _, e := range got {
			ids = append(ids, e.ID)
		}
		if !more {
			break
		}
		last := got[len(got)-1]
		after = &spec.EventCursor{At: last.TS, ID: last.ID}
	}
	if len(ids) != rows || !slices.IsSorted(ids) || len(slices.Compact(ids)) != rows {
		t.Errorf("read %d rows over the pages, want each of %d once, in order", len(ids), rows)
	}
	if all, err := w.EventsOfKind(t.Context(), "acme", "", at, at.Add(time.Hour)); err != nil || len(all) != rows {
		t.Errorf("EventsOfKind read %d rows, %v: want all %d", len(all), err, rows)
	}
}
