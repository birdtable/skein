//go:build cgo

package store

import (
	"database/sql"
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

// A row's size, counted from the text its data is held as, is the size the
// door's own encoding of it has, whatever its data holds: characters JSON
// escapes, numbers at their limits, lists and nothing at all.
//
// What it costs when this fails: a page grows past what a client reads of one
// answer, and the read of a fleet's events is refused.
func TestAnEventsSizeIsTheSizeItIsAnsweredAt(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	for name, data := range map[string]map[string]any{
		"none":    nil,
		"empty":   {},
		"escapes": {"text": "a <b> & \"c\" \\ \n\t\u2028 \x01 é 漢", "<k>": "v"},
		"numbers": {"small": 1e-7, "large": 1e21, "whole": 1 << 53, "part": 0.1, "less": -3},
		"nested":  {"list": []any{"a", 1, nil, true, map[string]any{"b": "<"}}, "why": nil},
	} {
		id := "e-" + name
		if err := w.PutEvent(t.Context(), spec.SpoolEvent{V: 1, ID: id, TS: at, Project: "acme", Machine: "box", Agent: "builder-2",
			Kind: "size." + name, Src: "hook", Data: data}, nil); err != nil {
			t.Fatal(err)
		}
		got, _, err := w.EventPage(t.Context(), "acme", "size."+name, at, at, nil)
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: %d rows, %v; want its one", name, len(got), err)
		}
		var fields sql.NullString
		if err := w.s.db.QueryRowContext(t.Context(), `SELECT fields::VARCHAR FROM events WHERE id = ?`, id).Scan(&fields); err != nil {
			t.Fatal(err)
		}
		line, err := json.Marshal(got[0])
		if err != nil {
			t.Fatal(err)
		}
		if n, err := lineSize(got[0], fields.String); err != nil || n != len(line) {
			t.Errorf("%s: counted as %d bytes, %v; the door answers %d: %s", name, n, err, len(line), line)
		}
	}
}

// A page after a cursor holds the rows after it and none before the time
// asked: a cursor from before that time moves nothing, and one inside it
// gives the rest, those of the cursor's own time with a later id among them.
//
// What it costs when this fails: a reader that pages through a fleet's events
// misses the rows at a page's edge, or is given older ones than it asked for.
func TestAPageAfterACursorStartsAtTheLaterOfTheTwo(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	for _, e := range []struct {
		id  string
		sec int
	}{{"a", 0}, {"b", 1}, {"c", 2}, {"d", 2}, {"e", 3}} {
		if err := w.PutEvent(t.Context(), spec.SpoolEvent{V: 1, ID: e.id, TS: at.Add(time.Duration(e.sec) * time.Second), Project: "acme", Kind: "stop", Src: "hook"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		from  int
		after *spec.EventCursor
		want  string
	}{
		{"no cursor", 1, nil, "bcde"},
		{"a cursor before from", 1, &spec.EventCursor{At: at, ID: "a"}, "bcde"},
		{"a cursor at from", 1, &spec.EventCursor{At: at.Add(time.Second), ID: "b"}, "cde"},
		{"a cursor among rows of one time", 0, &spec.EventCursor{At: at.Add(2 * time.Second), ID: "c"}, "de"},
		{"the last row", 0, &spec.EventCursor{At: at.Add(3 * time.Second), ID: "e"}, ""},
	} {
		got, more, err := w.EventPage(t.Context(), "acme", "stop", at.Add(time.Duration(c.from)*time.Second), at.Add(time.Minute), c.after)
		ids := ""
		for _, e := range got {
			ids += e.ID
		}
		if err != nil || more || ids != c.want {
			t.Errorf("%s: read %q, more %v, %v; want %q", c.name, ids, more, err, c.want)
		}
	}
}
