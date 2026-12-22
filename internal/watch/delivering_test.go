package watch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// postedInbox is an inbox that keeps each note posted, by agent.
type postedInbox struct{ posted map[string][]spec.InboxNote }

func (p *postedInbox) Post(_ context.Context, _, _, agent string, n spec.InboxNote) error {
	p.posted[agent] = append(p.posted[agent], n)
	return nil
}

func (p *postedInbox) Pending(string, string, string) (int, error) { return 0, nil }

// Delivering posts a finding's note to the inbox the build wired and
// appends its line to the spool the build wired, under the round's state
// folder; with nothing wired, each is refused by name, never dropped.
//
// What it costs when this fails: a lead is told nothing of its stalled
// agent, or the report finds no notice a round sent.
func TestDeliveringGoesThroughWhatTheBuildWired(t *testing.T) { //nolint:paralleltest // serial: it wires the build's inbox and spool
	d := Delivering(t.Context(), nil, Deps{})
	dirs := paths.Dirs{State: "/var/lib/skein"}
	restoreIn, restoreSpool := spec.RegisterInbox(nil), spec.RegisterSpoolAppend(nil)
	if err := d.Post(t.Context(), dirs, "acme", "hub", spec.InboxNote{Text: "x"}); !errors.Is(err, spec.ErrNotRegistered) {
		t.Errorf("a post with no inbox wired: %v, want it refused by name", err)
	}
	if err := d.Record(dirs, spec.SpoolEvent{}); !errors.Is(err, spec.ErrNotRegistered) {
		t.Errorf("a record with no spool wired: %v, want it refused by name", err)
	}
	restoreIn()
	restoreSpool()

	in := &postedInbox{posted: map[string][]spec.InboxNote{}}
	var recorded []string
	t.Cleanup(spec.RegisterInbox(in))
	t.Cleanup(spec.RegisterSpoolAppend(func(_ context.Context, state string, _ spec.EngineEvents, e spec.SpoolEvent) error {
		recorded = append(recorded, state+" "+e.Kind)
		return nil
	}))
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	if err := d.Post(t.Context(), dirs, "acme", "hub", spec.InboxNote{ID: "n1", At: at, From: "builder-2", Text: "builder-2 is stalled"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Record(dirs, spec.SpoolEvent{TS: at, Project: "acme", Kind: spec.SpoolNotified}); err != nil {
		t.Fatal(err)
	}
	if n := in.posted["hub"]; len(n) != 1 || n[0].ID != "n1" || n[0].Text != "builder-2 is stalled" {
		t.Errorf("hub's inbox: %+v", in.posted)
	}
	if len(recorded) != 1 || recorded[0] != "/var/lib/skein "+spec.SpoolNotified {
		t.Errorf("recorded %q, want the notice under the round's state folder", recorded)
	}
}
