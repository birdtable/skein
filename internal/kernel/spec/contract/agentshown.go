package contract

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ShownAgents checks spec.ShownAgents: nothing told is no row, a value is
// held as told, one left out stays, an unread count stays unread with its
// why, and an agent that can't be kept is named and the rest kept.
func ShownAgents(t *testing.T, factory func(*testing.T) spec.ShownAgents) {
	t.Helper()
	r, ctx := factory(t), t.Context()
	held := func() map[string]spec.AgentShown {
		t.Helper()
		rows, err := r.AgentsShown(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.IsSortedFunc(rows, func(a, b spec.AgentShown) int { return strings.Compare(a.Agent, b.Agent) }) {
			t.Errorf("the rows are not by name: %+v", rows)
		}
		out := map[string]spec.AgentShown{}
		for _, s := range rows {
			out[s.Agent] = s
		}
		return out
	}
	if got := held(); len(got) != 0 {
		t.Errorf("a fleet nothing was told of shows %+v", got)
	}
	used, dirty, since := 41000, 2, time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	hub := spec.AgentShown{Agent: "hub",
		State:   &spec.ShownState{State: "waiting on you", Note: "permission prompt", Asks: "Bash: make", Source: "hook", Since: since},
		Context: &spec.ShownContext{Used: &used, Limit: 160000},
		Work:    &spec.ShownWork{Dirty: &dirty, Why: "no upstream"},
		Need:    &spec.ShownNeed{Need: "permission", Why: "permission prompt"}}
	if err := r.ShowAgents(ctx, "acme", []spec.AgentShown{hub, {Agent: "builder-2", Context: &spec.ShownContext{Why: "no transcript"}}}); err != nil {
		t.Fatal(err)
	}
	got := held()
	if _, moved := got["hub"].With(hub, time.Now()); moved || got["hub"].State == nil || got["hub"].State.At.IsZero() {
		t.Errorf("hub is held as %+v, want what was told, with the time it was written", got["hub"])
	}
	if b := got["builder-2"]; b.State != nil || b.Work != nil || b.Need != nil || b.Context == nil || b.Context.Used != nil || b.Context.Why != "no transcript" {
		t.Errorf("builder-2 is held as %+v, want its context alone, unread and saying why", b)
	}
	err := r.ShowAgents(ctx, "acme", []spec.AgentShown{{Agent: "builder-2", Context: &spec.ShownContext{}}, {Agent: "hub", Need: &spec.ShownNeed{}}})
	if !errors.Is(err, spec.ErrRefusedRow) || !strings.Contains(err.Error(), "builder-2") {
		t.Errorf("an unread context with no why gave %v, want it refused, naming builder-2", err)
	}
	if s := held()["hub"]; s.Need == nil || s.Need.Need != "" || s.State == nil || s.State.Asks != "Bash: make" {
		t.Errorf("hub is held as %+v, want its need gone and the rest as it was", s)
	}
}

// ShowAgents is spec.ShownAgents's.
func (k *Kept) ShowAgents(_ context.Context, project string, shown []spec.AgentShown) error {
	if k.Down != nil {
		return k.Down
	}
	if k.shown == nil {
		k.shown = map[string]map[string]spec.AgentShown{}
	}
	if k.shown[project] == nil {
		k.shown[project] = map[string]spec.AgentShown{}
	}
	var refused []error
	for _, s := range shown {
		if err := s.Check(); err != nil {
			refused = append(refused, err)
			continue
		}
		if next, moved := k.shown[project][s.Agent].With(s, time.Now()); moved {
			k.shown[project][s.Agent] = next
		}
	}
	return errors.Join(refused...)
}

// AgentsShown is spec.ShownAgents's.
func (k *Kept) AgentsShown(_ context.Context, project string) ([]spec.AgentShown, error) {
	var out []spec.AgentShown
	for _, s := range k.shown[project] {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b spec.AgentShown) int { return strings.Compare(a.Agent, b.Agent) })
	return out, k.Down
}
