package spool

import (
	"context"
	"errors"
	"io/fs"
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

// A sent event is the one a day file would have held, filled, and no day file
// is written.
//
// What it costs when this fails: the database holds an event with no id or
// time, or the spool is still being written.
func TestASentEventWritesNoDayFile(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var sent sentTo
	if err := Send(t.Context(), &sent, d, Event{Project: "acme", Kind: QueueHeld, Src: "reconcile"}); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].ID == "" || sent[0].TS.IsZero() {
		t.Fatalf("sent %+v, want the one event, filled", sent)
	}
	dir, err := Dir(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the spool folder %s is there (%v)", dir, err)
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
