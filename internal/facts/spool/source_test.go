package spool

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The spool is a spec.EventSource: a package handed one reads a project's
// events over a span, oldest first, without importing facts/spool, and the
// spool's own names are kernel/spec's types, so its callers read as they did.
// Between keeps to the project and to the window, inclusive at both ends,
// across days; another project's events, and the same day's events outside
// the window, are left out.
//
// What it costs when this fails: report, talk and watch keep reading the
// spool through facts/spool, faking it in their tests, or a reader of the
// port gets a day's events outside the span it asked for.
func TestTheSpoolIsAnEventSource(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	day := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	from, to := day.Add(8*time.Hour), day.Add(24*time.Hour+9*time.Hour)
	for _, e := range []Event{
		{ID: "before", Project: "acme", Agent: "hub", TS: from.Add(-time.Minute)},
		{ID: "at-from", Project: "acme", Agent: "hub", TS: from},
		{ID: "builder", Project: "acme", Agent: "builder-2", TS: from.Add(time.Hour)},
		{ID: "other-project", Project: "tidy", Agent: "hub", TS: from.Add(time.Hour)},
		{ID: "next-day", Project: "acme", Agent: "hub", TS: day.Add(24*time.Hour + time.Hour)},
		{ID: "at-to", Project: "acme", Agent: "hub", TS: to},
		{ID: "after", Project: "acme", Agent: "hub", TS: to.Add(time.Minute)},
	} {
		e.Kind, e.Src = Attention, "hook"
		if err := Append(d, e); err != nil {
			t.Fatal(err)
		}
	}
	var src spec.EventSource = Source{Dirs: d}
	r, err := src.Between("acme", from, to)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range r.Events {
		ids = append(ids, e.ID)
	}
	if want := []string{"at-from", "builder", "next-day", "at-to"}; !slices.Equal(ids, want) {
		t.Errorf("the window from %s to %s holds %v, want %v", from, to, ids, want)
	}
	if r.Torn != 0 || r.Later != 0 || len(r.Unread) != 0 {
		t.Errorf("a clean spool read with torn %d, later %d, unread %v", r.Torn, r.Later, r.Unread)
	}
	if of := r.Of("builder-2"); len(of) != 1 || of[0].ID != "builder" {
		t.Errorf("builder-2's events: %+v", of)
	}
	// The source is the package's Between under the folders it holds, line
	// for line.
	direct, err := Between(d, "acme", from, to)
	if err != nil || !slices.EqualFunc(direct.Events, r.Events, func(a, b Event) bool { return a.ID == b.ID }) {
		t.Errorf("the source read %v, and Between %v (%v)", ids, direct.Events, err)
	}
	// With no state folder it refuses by name, as the spool does.
	if _, err := (Source{}).Between("acme", from, to); err == nil {
		t.Error("a source with no state folder read the spool")
	}
}
