package watch

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/hourshare"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: a refused agent's lead hears nothing, or
// hears it at every refusal.
func TestAShareRefusalIsTheLeadsFindingOnceASpell(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	refused := func(at time.Time) spec.SpoolEvent {
		return Pare(spec.SpoolEvent{Agent: "builder", Kind: spec.SpoolGuardDecision, TS: at, Data: map[string]any{"guard": hourshare.Share}})
	}
	a := Agent{Name: "builder", Parent: "hub"}
	of := func(events []spec.SpoolEvent, at time.Time) (got []Finding) {
		for _, f := range Assess(a, events, at, Defaults) {
			if f.Kind == ShareSpent {
				got = append(got, f)
			}
		}
		return got
	}
	events := []spec.SpoolEvent{refused(now.Add(-3 * time.Hour)), refused(now.Add(-50 * time.Minute))}
	first := of(events, now)
	if len(first) != 1 || first[0].Lead != "hub" || !first[0].Since.Equal(events[1].TS) {
		t.Fatalf("findings %+v, want one for hub, dated by this spell", first)
	}
	later := of(append(events, refused(now.Add(5*time.Minute))), now.Add(6*time.Minute))
	if len(later) != 1 || later[0].Key() != first[0].Key() {
		t.Errorf("a second refusal of the spell is a new episode: %+v", later)
	}
	if got := of(events, now.Add(time.Hour)); len(got) != 0 {
		t.Errorf("an hour after the last refusal: %+v, want none", got)
	}
	if !kept(first[0].Key(), nil, now.Add(time.Hour)) {
		t.Error("a told spell's rows are not kept")
	}
}
