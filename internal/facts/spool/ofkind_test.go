package spool

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A read of one kind decodes only the lines that hold the kind as Append
// writes it: the kind's events come back, and so does another kind's event
// whose data holds those bytes, with its own Kind for the reader to check.
// Every other line, a torn one among them, is passed over undecoded and
// not counted. A read of every kind is as it was.
//
// What it costs when this fails: the forge shim decodes the whole day's
// spool on every counted call, or a call is not counted.
func TestAReadOfOneKindDecodesOnlyItsLines(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	for i, e := range []Event{
		{TS: at, Project: "acme", Agent: "builder-2", Kind: ForgeCall, Src: SrcForge, Data: map[string]any{KeyForgeAPI: "rest"}},
		{TS: at.Add(time.Second), Project: "acme", Agent: "hub", Kind: "hook.Stop", Src: "hook"},
		{TS: at.Add(2 * time.Second), Project: "acme", Agent: "hub", Kind: "hook.Notification", Src: "hook", Data: map[string]any{"kind": ForgeCall}},
		{TS: at.Add(3 * time.Second), Project: "acme", Agent: "builder-2", Kind: ForgeCall, Src: SrcForge, Data: map[string]any{KeyForgeAPI: "graphql"}},
	} {
		e.ID = NewID(e.TS)
		if err := Append(d, e); err != nil {
			t.Fatalf("event %d: %v", i, err)
		}
	}
	dir, err := Dir(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(Day(dir, at), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{torn\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	kinds := func(r Read) []string {
		var out []string
		for _, e := range r.Events {
			out = append(out, e.Kind)
		}
		return out
	}
	one, err := KindSource{Dirs: d, Kind: ForgeCall}.Between("acme", at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{ForgeCall, "hook.Notification", ForgeCall}; !slices.Equal(kinds(one), want) || one.Torn != 0 {
		t.Errorf("one kind: %v, %d torn; want %v and none torn", kinds(one), one.Torn, want)
	}
	all, err := Between(d, "acme", at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Events) != 4 || all.Torn != 1 {
		t.Errorf("every kind: %v, %d torn; want the 4 and the torn line", kinds(all), all.Torn)
	}
}
