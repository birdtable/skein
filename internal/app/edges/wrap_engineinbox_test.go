package edges

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// inboxRows is spec.InboxRows of the test's own: what it was handed, and
// Down, its every call's error where set.
type inboxRows struct {
	held  []spec.HeldNote
	calls []string
	Down  error
}

func (f *inboxRows) HoldNote(_ context.Context, n spec.HeldNote) error {
	f.calls = append(f.calls, "hold")
	f.held = append(f.held, n)
	return f.Down
}

func (f *inboxRows) HeldNotes(context.Context, string, string, string) ([]spec.HeldNote, error) {
	f.calls = append(f.calls, "held")
	return f.held, f.Down
}

func (f *inboxRows) HandNotes(context.Context, string, string, string, []string, time.Time) error {
	f.calls = append(f.calls, "hand")
	return f.Down
}

func (f *inboxRows) DropNotes(context.Context, string, string, string, spec.LetGo) error {
	f.calls = append(f.calls, "drop")
	return f.Down
}

// The inbox's wrapper carries each call and its answer, and records each
// note held, handed and dropped, and a read only where it fails.
//
// What it costs when this fails: a note the Engine held is not carried, or
// its failure lost, or every hook's read of an inbox fills the spool.
func TestTheInboxWrapperCarriesEachCallAndRecordsAReadOnlyWhereItFails(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	events := 0
	rec := &Recorder{Project: "acme", Append: func(event.Event) error { events++; return nil }}
	ctx := context.Background()
	inner := &inboxRows{}
	in, err := WrapInboxRows(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	note := spec.HeldNote{Project: "acme", Machine: "box", Agent: "builder-2", ID: "send-1", From: "hub", Text: "take #7"}
	if err := in.HoldNote(ctx, note); err != nil {
		t.Fatal(err)
	}
	if got, err := in.HeldNotes(ctx, "acme", "box", "builder-2"); err != nil || len(got) != 1 || got[0].ID != "send-1" {
		t.Errorf("held %+v, %v", got, err)
	}
	if err := errors.Join(in.HandNotes(ctx, "acme", "box", "builder-2", []string{"send-1"}, time.Time{}),
		in.DropNotes(ctx, "acme", "box", "builder-2", spec.LetGo{IDs: []string{"send-1"}})); err != nil {
		t.Fatal(err)
	}
	if events != 3 || len(inner.calls) != 4 {
		t.Errorf("%d events for %v, want 3: a read that answers is not recorded", events, inner.calls)
	}
	inner.Down = spec.ErrEngineDown
	if _, err := in.HeldNotes(ctx, "acme", "box", "builder-2"); !errors.Is(err, spec.ErrEngineDown) || events != 4 {
		t.Errorf("a failed read: %v, %d events; want ErrEngineDown, recorded", err, events)
	}
}
