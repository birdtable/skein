package unsent

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An event's file stays until it is sent or taken in: one the database can't
// take now is given again, one it refuses is kept and not given again, and
// the session reads as behind for as long as any is there.
//
// What it costs when this fails: an event is lost, or a session whose rows
// lack it is read from them.
func TestAnUnsentEventStaysUntilItsRowIsWritten(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	marked := func() []string {
		t.Helper()
		m, err := Sessions(state, "acme")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for s := range m {
			out = append(out, s)
		}
		slices.Sort(out)
		return out
	}
	hold := func(id, session string) func() {
		t.Helper()
		sent, err := Hold(state, spec.SpoolEvent{ID: id, Project: "acme", Session: session, Kind: "turn.start"})
		if err != nil {
			t.Fatal(err)
		}
		return sent
	}
	hold("a", "s,1/..")()
	if got := marked(); len(got) != 0 {
		t.Fatalf("a sent event left %q", got)
	}
	hold("b", "s,1/..")
	hold("c", "s2")
	var given []string
	take := func(err error) error {
		given = nil
		return TakeIn(state, func(e spec.SpoolEvent, _ []byte) error {
			given = append(given, e.ID)
			if e.ID == "c" {
				return spec.ErrRefusedRow
			}
			return err
		})
	}
	down := errors.New("no database")
	if err := take(down); !errors.Is(err, down) || !reflect.DeepEqual(marked(), []string{"s,1/..", "s2"}) {
		t.Fatalf("a database that is down: %v, %q", err, marked())
	}
	if err := take(nil); !errors.Is(err, spec.ErrRefusedRow) || !reflect.DeepEqual(marked(), []string{"s2"}) {
		t.Fatalf("taken in: %v, %q", err, marked())
	}
	if err := take(nil); err != nil || len(given) != 0 || !reflect.DeepEqual(marked(), []string{"s2"}) {
		t.Errorf("a refused event: given %q again, %v, marked %q", given, err, marked())
	}
}

// An event whose data went as content is whole again for its file, and as its
// row once more brings the same content.
//
// What it costs when this fails: a large command whose row was not written is
// kept as a file the database refuses, and is gone from the history.
func TestAnEventTakenApartForItsRowIsWholeAgain(t *testing.T) {
	t.Parallel()
	for name, data := range map[string]map[string]any{
		"large": {"command": strings.Repeat("x", MaxFields+1)}, "small": {"command": "ls"}, "none": nil,
	} {
		e := spec.SpoolEvent{ID: "a", Project: "acme", Kind: "PreToolUse", Data: data}
		row, payload, err := Content(e)
		if err != nil {
			t.Fatal(err)
		}
		whole, err := Whole(row, payload)
		if err != nil || !reflect.DeepEqual(whole, e) {
			t.Errorf("%s: whole again is not the event (%v)", name, err)
		}
		if again, p, err := Content(whole); err != nil || !reflect.DeepEqual(again, row) || !slices.Equal(p, payload) {
			t.Errorf("%s: its row again is not the row it was (%v)", name, err)
		}
	}
	if _, err := Whole(spec.SpoolEvent{ID: "a", DataBlob: "d"}, []byte("{")); err == nil {
		t.Error("data that can't be read made an event")
	}
}
