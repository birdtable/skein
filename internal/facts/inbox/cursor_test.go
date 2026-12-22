package inbox

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

func cursorFixture(t *testing.T) paths.Dirs {
	t.Helper()
	d := paths.Dirs{State: t.TempDir()}
	for _, id := range []string{"1", "2"} {
		if err := Post(t.Context(), d, "acme", "builder-2", Note{ID: id, At: time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC), From: "hub", Text: "note " + id}); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

// A note is handed out, then taken once its wake is written; a restart
// after that delivers nothing again.
//
// What it costs when this fails: an agent reads the same order twice, and
// acts on it twice.
func TestCursorATakeThenARestartDeliversTheNoteOnce(t *testing.T) {
	d := cursorFixture(t)
	notes, mark, err := Held(d, "acme", "builder-2")
	if err != nil || len(notes) != 2 {
		t.Fatalf("held %d, %v", len(notes), err)
	}
	if err := Handed(d, "acme", "builder-2", mark); err != nil {
		t.Fatal(err)
	}
	if err := TakeTo(t.Context(), d, "acme", "builder-2", mark); err != nil {
		t.Fatal(err)
	}
	if again, _, _ := Held(d, "acme", "builder-2"); len(again) != 0 {
		t.Fatalf("a taken note came again: %+v", again)
	}
}

// A crash between the hand-out and the take redelivers the note, marked
// redelivered, and a note written after the hand-out comes unmarked.
//
// What it costs when this fails: a wind-down order lost to a crash, or one
// redelivered as if it were new.
func TestCursorACrashBetweenTheHandOutAndTheTakeRedeliversMarked(t *testing.T) {
	d := cursorFixture(t)
	_, mark, _ := Held(d, "acme", "builder-2")
	if err := Handed(d, "acme", "builder-2", mark); err != nil {
		t.Fatal(err)
	}
	// the process ends here: no TakeTo
	if err := Post(t.Context(), d, "acme", "builder-2", Note{ID: "3", At: time.Now(), From: "hub", Text: "note 3"}); err != nil {
		t.Fatal(err)
	}
	notes, _, err := Held(d, "acme", "builder-2")
	if err != nil || len(notes) != 3 {
		t.Fatalf("a crash lost a note: %d held, %v", len(notes), err)
	}
	for i, want := range []bool{true, true, false} {
		if notes[i].Redelivered != want {
			t.Errorf("note %s redelivered = %v, want %v", notes[i].ID, notes[i].Redelivered, want)
		}
	}
	w := Wake(notes)
	if strings.Count(w, "redelivered") != 2 {
		t.Errorf("the wake marks %q", w)
	}
}

// A hand-out mark below the one recorded changes nothing, and a take of a
// redelivered note clears the mark with it.
func TestCursorTheHandedMarkOnlyMovesForward(t *testing.T) {
	d := cursorFixture(t)
	if err := Handed(d, "acme", "builder-2", 2); err != nil {
		t.Fatal(err)
	}
	if err := Handed(d, "acme", "builder-2", 1); err != nil {
		t.Fatal(err)
	}
	notes, _, _ := Held(d, "acme", "builder-2")
	if !notes[0].Redelivered || !notes[1].Redelivered {
		t.Errorf("a lower mark took back a hand-out: %+v", notes)
	}
	if err := TakeTo(t.Context(), d, "acme", "builder-2", 2); err != nil {
		t.Fatal(err)
	}
	if n, _ := Pending(d, "acme", "builder-2"); n != 0 {
		t.Errorf("%d held after the take", n)
	}
}
