//go:build cgo

package main

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's database, as the Engine opens it, binds an agent to the session
// whose start it takes in, by the hook's rules: a start for session A taken
// in after the agent's binding holds a later start's session B, as one sent
// late from the unsent file after the Engine was down, leaves B (R5: kept,
// not defaulted), and B's binding is read back whole.
//
// What it costs when this fails: a start replayed after an outage binds the
// agent back to a session that ended, and status, a stop and a resume act
// on the wrong conversation.
func TestTheEngineKeepsANewerBindingAgainstALateStart(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	b := databases{dirs: paths.Dirs{Home: root, State: root, Config: root}}
	db, err := b.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := db.(*store.Writer) //nolint:forcetypeassert // the cgo build opens a fleet through its writer
	at := time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)
	start := func(id, session string, ts time.Time) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, TS: ts, Project: "acme", Agent: "hub", Session: session, Kind: spec.SpoolSessionStart, Src: "hook",
			RunID: "run-" + session, Data: map[string]any{"source": "startup", "transcript": "/t/" + session + ".jsonl", "home": "work"}}
	}
	for _, e := range []spec.SpoolEvent{start("e-b", "s-b", at), start("e-a", "s-a", at.Add(-time.Minute))} {
		if err := w.PutEvent(t.Context(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.Binding(t.Context(), "acme", "hub")
	if err != nil || got.SessionID != "s-b" || got.RunID != "run-s-b" || got.Transcript != "/t/s-b.jsonl" || got.Home != "work" || !got.At.Equal(at) {
		t.Errorf("hub is bound to %+v %v, want s-b kept against the late start of s-a", got, err)
	}
}
