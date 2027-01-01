package unsent

import (
	"errors"
	"reflect"
	"slices"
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
		return TakeIn(state, "acme", func(puts []spec.EventPut) (int, error) {
			for _, p := range puts {
				given = append(given, p.Event.ID)
				if p.Event.ID == "c" {
					return 0, spec.ErrRefusedRow
				}
			}
			if err != nil {
				return 0, err
			}
			return len(puts), nil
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
