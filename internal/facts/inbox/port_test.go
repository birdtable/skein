package inbox

import (
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A note posted through the port with no id is given one where it is
// written, a ULID of its time, and a note that names its id keeps it: a
// caller through the port, as the Orchestrator's notices are, mints none.
//
// What it costs when this fails: notices land with no id, so a delivery
// that counts notes by id takes two as one, or one twice.
func TestThePortGivesANoteWithNoIDOne(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	if err := (Port{}).Post(t.Context(), state, "acme", "hub", spec.InboxNote{At: at, From: "builder-2", Text: "builder-2 is stalled"}); err != nil {
		t.Fatal(err)
	}
	if err := (Port{}).Post(t.Context(), state, "acme", "hub", spec.InboxNote{ID: "n1", At: at, From: "builder-2", Text: "again"}); err != nil {
		t.Fatal(err)
	}
	notes, _, err := Held(paths.Dirs{State: state}, "acme", "hub")
	if err != nil || len(notes) != 2 {
		t.Fatalf("hub's notes: %+v, %v; want two", notes, err)
	}
	id, err := ulid.ParseStrict(notes[0].ID)
	if err != nil || !ulid.Time(id.Time()).Equal(at) {
		t.Errorf("the note with no id has %q (%v), want a ULID of %s", notes[0].ID, err, at)
	}
	if notes[1].ID != "n1" {
		t.Errorf("the note that named its id has %q, want n1", notes[1].ID)
	}
}
