package cswap

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A usage.json with a scoped fable window at 99% reads it by name
// with its reset, apart from the all-models week, which keeps its own 40%;
// a scoped window with no share reads its share nil, never 0; a reading with
// no scoped list reads none; a list of the wrong shape, or a window with no
// name, reads unread and leaves the all-models windows read.
//
// What it costs when this fails: an agent on the scoped model starts on an
// account whose model week is spent, or the all-models week takes the
// scoped share and every start on the account is held.
func TestScoped(t *testing.T) {
	rows, why := readUsage(filepath.Join("testdata", "usage_scoped.json"))
	if why != "" {
		t.Fatal(why)
	}
	read := func(n string) Account {
		var a Account
		a.fill(rows[n])
		return a
	}
	a := read("1")
	if a.Why != "" || a.ScopedWhy != "" || a.WeekPct == nil || *a.WeekPct != 40 {
		t.Errorf("the all-models week reads %s, want 40%%: %+v", pct(a.WeekPct), a)
	}
	f, ok := a.ScopedWindow("fable")
	if !ok || f.Pct == nil || *f.Pct != 99 || f.Reset == nil || !f.Reset.Equal(time.Date(2026, 11, 6, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("the fable week reads %s, reset %v, found %v", pct(f.Pct), f.Reset, ok)
	}
	if b, ok := a.ScopedWindow("model-b"); !ok || b.Pct != nil || b.Reset == nil {
		t.Errorf("a scoped window with no share: %+v %v, want its share nil", b, ok)
	}
	if _, ok := a.ScopedWindow("model-c"); ok {
		t.Error("a window the reading does not hold was found")
	}
	if a := read("2"); a.Scoped != nil || a.ScopedWhy != "" || a.Why != "" {
		t.Errorf("no scoped list: %+v, want none and no reason", a)
	}
	for _, n := range []string{"3", "4"} {
		a := read(n)
		if a.Scoped != nil || a.ScopedWhy == "" || a.Why != "" || a.WeekPct == nil {
			t.Errorf("account %s, a malformed list: %+v, want unread said and the week read", n, a)
		}
	}
	if a := read("3"); !strings.Contains(a.ScopedWhy, "not a list") {
		t.Errorf("a list that is an object: %q", a.ScopedWhy)
	}
	if a := read("4"); !strings.Contains(a.ScopedWhy, "has no name") {
		t.Errorf("a window with no name: %q", a.ScopedWhy)
	}
	// The port carries them to the account guard as read (#2065).
	q, err := quotaOf("default", read("1"))
	if err != nil || q.Scoped == nil || len(q.Scoped.Windows) != 2 || q.Scoped.Windows[0].Name != "fable" || pct(q.Scoped.Windows[0].Pct) != "99%" || q.Scoped.Windows[1].Pct != nil {
		t.Errorf("the port's scoped weeks: %+v, %v, want fable at 99%% and model-b unread", q.Scoped, err)
	}
	if q, err := quotaOf("default", read("2")); err != nil || q.Scoped != nil {
		t.Errorf("no scoped list through the port: %+v, %v, want none", q.Scoped, err)
	}
	if q, err := quotaOf("default", read("3")); err != nil || q.Scoped == nil || q.Scoped.Windows != nil || !strings.Contains(q.Scoped.Why, "not a list") {
		t.Errorf("a malformed list through the port: %+v, %v, want unread with why", q.Scoped, err)
	}
}

// pct is a share as a test prints it: its value, or unread for nil.
func pct(p *float64) string {
	if p == nil {
		return "unread"
	}
	return strconv.FormatFloat(*p, 'f', -1, 64) + "%"
}
