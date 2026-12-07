package cmd

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

func TestTheWorkersRoundIsCarriedOutByTheHost(t *testing.T) {
	t.Parallel()
	fl := &crew{}
	fl.World.Observed = map[string]plan.Observed{"hub": {Held: true}, "builder-2": {Held: true, Dead: true}}
	if hosted(hosting.One, fl, plan.Deps{}).Host != nil {
		t.Fatal("a round that is not the Engine's worker's went through the Host")
	}
	fl.Rows = &agentrows.Sender{}
	host := hosted(hosting.One, fl, plan.Deps{}).Host
	for _, c := range []struct {
		agent, do string
		carried   bool
	}{
		{"hub", spec.HostStart, false},
		{"hub", spec.HostPark, true},
		{"builder-2", spec.HostStart, true},
		{"builder-3", spec.HostStart, true},
		{"builder-3", spec.HostSleep, false},
	} {
		carried := false
		_, err := host(t.Context(), spec.HostAction{Agent: c.agent, Do: c.do}, func(context.Context) (string, error) {
			carried = true
			return "done", nil
		})
		if err != nil || carried != c.carried {
			t.Errorf("%s %s: carried %v with error %v, want carried %v", c.do, c.agent, carried, err, c.carried)
		}
	}
}
