package event

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type sentTo []spec.SpoolEvent

func (s *sentTo) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	*s = append(*s, e)
	return errors.New("no engine")
}

// rowsOf takes every event it is given as a row.
type rowsOf []spec.SpoolEvent

func (r *rowsOf) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	*r = append(*r, e)
	return nil
}

// A sent event whose row is written is filled, and no file is written
// under the state folder.
//
// What it costs when this fails: the database holds an event with no id or
// time, or a file is still written beside the row.
func TestASentEventWritesNoFile(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var sent rowsOf
	if err := Send(t.Context(), &sent, d, Event{Project: "acme", Kind: QueueHeld, Src: "reconcile"}); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].ID == "" || sent[0].TS.IsZero() {
		t.Fatalf("sent %+v, want the one event, filled", sent)
	}
	if left, err := os.ReadDir(d.State); err != nil || len(left) != 0 {
		t.Errorf("the state folder holds %v (%v), want nothing", left, err)
	}
}

type taken struct{}

func (taken) PutEvent(context.Context, spec.SpoolEvent, []byte) error { return nil }

// An event whose send fails is held as unsent, one whose row is written is
// not, and a forge call, a count that may be lost, never is.
//
// What it costs when this fails: a note's delivery or a held start never
// reaches the database.
func TestAnEventWhoseSendFailsIsHeld(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		to   spec.EngineEvents
		kind string
		held bool
	}{
		{"a failed send", &sentTo{}, QueueHeld, true},
		{"nothing to send to", nil, QueueHeld, true},
		{"a written row", taken{}, QueueHeld, false},
		{"a forge call", &sentTo{}, ForgeCall, false},
	} {
		d := paths.Dirs{State: isolate.TempDir(t)}
		if err := Send(t.Context(), c.to, d, Event{Project: "acme", Session: "s1", Kind: c.kind, Src: "reconcile"}); err != nil {
			t.Fatal(err)
		}
		left, err := unsent.Sessions(d.State, "acme")
		if err != nil || left["s1"] != c.held {
			t.Errorf("%s: held %v (%v), want %v", c.name, left, err, c.held)
		}
	}
}
