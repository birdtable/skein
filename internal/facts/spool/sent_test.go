package spool

import (
	"context"
	"errors"
	"reflect"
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

// An appended event is sent as the line holds it, and a send that fails
// leaves the append as it was.
//
// What it costs when this fails: the database holds another event than the
// spool, or a command fails because no engine runs.
func TestAnAppendedEventIsSentAsItsLine(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var sent sentTo
	if err := AppendSent(t.Context(), &sent, d, Event{Project: "acme", Kind: QueueHeld, Src: "reconcile"}); err != nil {
		t.Fatal(err)
	}
	dir, err := Dir(d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 {
		t.Fatalf("sent %+v, want the one event", sent)
	}
	rd, err := Between(d, "acme", sent[0].TS, sent[0].TS)
	if err != nil || len(rd.Events) != 1 || !reflect.DeepEqual(rd.Events[0], sent[0]) {
		t.Errorf("the spool in %s holds %+v (%v), and %+v was sent", dir, rd.Events, err, sent[0])
	}
}

type taken struct{}

func (taken) PutEvent(context.Context, spec.SpoolEvent, []byte) error { return nil }

// An event whose send fails is held as unsent, one whose row is written is
// not, and a forge call, a count that may be lost, never is.
//
// What it costs when this fails: a note's delivery or a held start never
// reaches the database once the spool is gone.
func TestAnEventWhoseSendFailsIsHeld(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		to   spec.EngineEvents
		kind string
		held bool
	}{
		{"a failed send", &sentTo{}, QueueHeld, true},
		{"a written row", taken{}, QueueHeld, false},
		{"a forge call", &sentTo{}, ForgeCall, false},
	} {
		d := paths.Dirs{State: isolate.TempDir(t)}
		if err := AppendSent(t.Context(), c.to, d, Event{Project: "acme", Session: "s1", Kind: c.kind, Src: "reconcile"}); err != nil {
			t.Fatal(err)
		}
		left, err := unsent.Sessions(d.State, "acme")
		if err != nil || left["s1"] != c.held {
			t.Errorf("%s: held %v (%v), want %v", c.name, left, err, c.held)
		}
	}
}
