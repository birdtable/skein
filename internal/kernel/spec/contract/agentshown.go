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
// why, a pane is held for the run it was read in, an agent that can't be kept
// is named and the rest kept, and a dropped one is held no more, though a
// stop of it then tells its unsaved work.
func ShownAgents(t *testing.T, factory func(*testing.T) spec.ShownAgents) {
	t.Helper()
	r, ctx := factory(t), t.Context()
	if got := heldShown(t, r); len(got) != 0 {
		t.Errorf("a fleet nothing was told of shows %+v", got)
	}
	used, dirty, since := 41000, 2, time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	lead := spec.AgentShown{Agent: hub,
		State:   &spec.ShownState{State: "waiting on you", Note: "permission prompt", Asks: "Bash: make", Source: "hook", Since: since},
		Context: &spec.ShownContext{Used: &used, Limit: 160000},
		Work:    &spec.ShownWork{Dirty: &dirty, Why: "no upstream"},
		Need:    &spec.ShownNeed{Need: "permission", Why: "permission prompt"},
		Pane:    &spec.ShownPane{Why: "its state was read without its pane"}}
	if err := r.ShowAgents(ctx, "acme", []spec.AgentShown{lead, {Agent: builder, Context: &spec.ShownContext{Why: "no transcript"}}}); err != nil {
		t.Fatal(err)
	}
	got := heldShown(t, r)
	if _, moved := got[hub].With(lead, time.Now()); moved || got[hub].State == nil || got[hub].State.At.IsZero() {
		t.Errorf("hub is held as %+v, want what was told, with the time it was written", got[hub])
	}
	if b := got[builder]; b.State != nil || b.Work != nil || b.Need != nil || b.Pane != nil || b.Context == nil || b.Context.Used != nil || b.Context.Why != "no transcript" {
		t.Errorf("builder-2 is held as %+v, want its context alone, unread and saying why", b)
	}
	err := r.ShowAgents(ctx, "acme", []spec.AgentShown{{Agent: builder, Context: &spec.ShownContext{}}, {Agent: hub, Need: &spec.ShownNeed{}}})
	if !errors.Is(err, spec.ErrRefusedRow) || !strings.Contains(err.Error(), builder) {
		t.Errorf("an unread context with no why gave %v, want it refused, naming builder-2", err)
	}
	if s := heldShown(t, r)[hub]; s.Need == nil || s.Need.Need != "" || s.State == nil || s.State.Asks != "Bash: make" {
		t.Errorf("hub is held as %+v, want its need gone and the rest as it was", s)
	}
	keepsPanes(t, r, since)
	dropsShown(t, r)
}

// keepsPanes is ShownAgents' part on a pane, of an r that holds a row of hub.
func keepsPanes(t *testing.T, r spec.ShownAgents, started time.Time) {
	t.Helper()
	exit, other := 1, 2
	for _, p := range []spec.ShownPane{{Pane: spec.PaneHeld, Started: started}, {Pane: spec.PaneGone, Exit: &exit, Started: started}, {Pane: spec.PaneGone, Exit: &other, Started: started}} {
		if err := r.ShowAgents(t.Context(), "acme", []spec.AgentShown{{Agent: hub, Pane: &p}}); err != nil {
			t.Fatal(err)
		}
		got := heldShown(t, r)[hub].Pane
		if got == nil || got.Pane != p.Pane || (got.Exit == nil) != (p.Exit == nil) || got.Exit != nil && *got.Exit != *p.Exit || got.At.IsZero() || !got.Of(started) || got.Of(started.Add(time.Second)) {
			t.Errorf("a pane told as %+v is held as %+v, want it as told, of the run begun then alone", p, got)
		}
	}
	for _, p := range []spec.ShownPane{{}, {Pane: "open"}, {Pane: spec.PaneHeld, Exit: &exit}, {Why: "no answer", Exit: &exit}} {
		if err := r.ShowAgents(t.Context(), "acme", []spec.AgentShown{{Agent: hub, Pane: &p}}); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("a pane told as %+v gave %v, want it refused", p, err)
		}
	}
}

// heldShown is what r holds of acme's agents, by name.
func heldShown(t *testing.T, r spec.ShownAgents) map[string]spec.AgentShown {
	t.Helper()
	rows, err := r.AgentsShown(t.Context(), "acme")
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

// dropsShown is ShownAgents' part on a drop, of an r that holds rows of hub
// and builder-2.
func dropsShown(t *testing.T, r spec.ShownAgents) {
	t.Helper()
	ctx := t.Context()
	if err := r.DropShown(ctx, "acme", []string{builder, ""}); !errors.Is(err, spec.ErrRefusedRow) || len(heldShown(t, r)) != 2 {
		t.Errorf("a drop that names no agent gave %v and left %+v, want it refused and both rows there", err, heldShown(t, r))
	}
	if err := r.DropShown(ctx, "acme", []string{builder, "gone"}); err != nil {
		t.Errorf("a drop of builder-2 and of one nothing is held of: %v", err)
	}
	dirty, unpushed := 3, 1
	stops := spec.ShownWork{Dirty: &dirty, Unpushed: &unpushed}
	if err := r.ShowAgents(ctx, "acme", []spec.AgentShown{{Agent: builder, Work: &stops}, {Agent: hub, Work: &stops}}); err != nil {
		t.Errorf("what two stops read, one of them of a dropped agent: %v", err)
	}
	if got := heldShown(t, r); len(got) != 1 || got[hub].State == nil || got[hub].Work.Dirty == nil || *got[hub].Work.Dirty != dirty {
		t.Errorf("builder-2 dropped, then stopped, what is held is %+v, want hub's row alone, with what its stop read", got)
	}
	// the same work read in a later run moves its time; in the same run, or
	// one not known, it moves nothing
	was := heldShown(t, r)[hub].Work.At
	for _, ran := range []time.Time{{}, was} {
		again := spec.ShownWork{Dirty: &dirty, Unpushed: &unpushed, At: ran}
		if err := r.ShowAgents(ctx, "acme", []spec.AgentShown{{Agent: hub, Work: &again}}); err != nil {
			t.Error(err)
		}
		if got := heldShown(t, r)[hub].Work.At; !got.Equal(was) {
			t.Errorf("the same work told of the run at %v moved its time from %v to %v", ran, was, got)
		}
	}
	time.Sleep(5 * time.Millisecond)
	later := spec.ShownWork{Dirty: &dirty, Unpushed: &unpushed, At: was.Add(2 * time.Millisecond)}
	if err := r.ShowAgents(ctx, "acme", []spec.AgentShown{{Agent: hub, Work: &later}}); err != nil {
		t.Error(err)
	}
	if got := heldShown(t, r)[hub].Work.At; got.Before(later.At) {
		t.Errorf("the same work read in a run begun at %v is held as read at %v", later.At, got)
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

// DropShown is spec.ShownAgents's.
func (k *Kept) DropShown(_ context.Context, project string, agents []string) error {
	if k.Down != nil {
		return k.Down
	}
	if slices.Contains(agents, "") {
		return spec.ErrRefusedRow
	}
	for _, a := range agents {
		delete(k.shown[project], a)
	}
	return nil
}
