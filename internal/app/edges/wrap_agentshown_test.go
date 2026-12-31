package edges

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type fakeShown struct {
	told []spec.AgentShown
	gone []string
	err  error
}

func (f *fakeShown) ShowAgents(_ context.Context, _ string, shown []spec.AgentShown) error {
	f.told = shown
	return f.err
}

func (f *fakeShown) AgentsShown(context.Context, string) ([]spec.AgentShown, error) {
	return f.told, f.err
}

func (f *fakeShown) DropShown(_ context.Context, _ string, agents []string) error {
	f.gone = agents
	return f.err
}

// The wrapped rows hand on what is told and what is read as they were, an
// unread count still unread and a refusal still one, one edge event a call.
//
// What it costs when this fails: a screen shows 0 for a count nobody read
// (R5), or a row the Engine refused reads as kept.
func TestWrapShownAgents(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	var got []event.Event
	rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
	bare := &fakeShown{}
	w, err := WrapShownAgents(bare, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	unread := spec.AgentShown{Agent: "hub", Context: &spec.ShownContext{Why: "no transcript"}}
	if err := w.ShowAgents(t.Context(), "acme", []spec.AgentShown{unread}); err != nil {
		t.Fatal(err)
	}
	rows, err := w.AgentsShown(t.Context(), "acme")
	if err != nil || len(rows) != 1 || rows[0].State != nil || rows[0].Context == nil || rows[0].Context.Used != nil || rows[0].Context.Why != "no transcript" {
		t.Errorf("read %+v (%v), want the one row as it was told", rows, err)
	}
	bare.err = spec.ErrRefusedRow
	if err := w.ShowAgents(t.Context(), "acme", nil); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a refused row gave %v, want the refusal", err)
	}
	if err := w.DropShown(t.Context(), "acme", []string{"hub"}); !errors.Is(err, spec.ErrRefusedRow) || len(bare.gone) != 1 || bare.gone[0] != "hub" {
		t.Errorf("a drop of hub gave %v and dropped %v, want the refusal of hub's", err, bare.gone)
	}
	if len(got) != 4 {
		t.Errorf("%d edge events, want one per call", len(got))
	}
}
