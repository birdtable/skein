package plan_test

import (
	"context"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

func TestASleepAndAParkGoThroughTheHostAndAWaitDoesNot(t *testing.T) {
	t.Parallel()
	var took []string
	down := func(context.Context, plan.Agent, plan.Action, plan.Observed) (string, error) {
		t.Error("the Host was passed by")
		return "", nil
	}
	d := plan.Deps{Sleep: down, Park: down,
		Host: func(_ context.Context, a spec.HostAction, _ func(context.Context) (string, error)) (string, error) {
			took = append(took, a.Project+" "+a.Do+" "+a.Agent+": "+a.Reason)
			return "taken", nil
		}}
	plan.Apply(t.Context(), plan.Plan{Project: "acme", Actions: []plan.Action{
		{Do: plan.Wait, Agent: "hub", Reason: "no room"},
		{Do: plan.Sleep, Agent: "builder-2", Reason: "idle"},
		{Do: plan.Park, Agent: "builder-3", Reason: "room"},
	}}, nil, nil, d)
	if want := []string{"acme sleep builder-2: idle", "acme park builder-3: room"}; !slices.Equal(took, want) {
		t.Errorf("the Host took %q, want %q", took, want)
	}
}
