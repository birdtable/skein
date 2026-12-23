package loop

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A round's read is a sight for each agent it read: running where its
// launcher holds it alive or adopt bound it and it runs, parked where a
// park holds it, stopped otherwise; none for one never started, unread,
// or whose bound process may still run. The launcher is the session's,
// then the agent's own, then the roster's.
func TestSightsAreWhatTheRoundRead(t *testing.T) {
	t.Parallel()
	agents := []plan.Agent{{Name: "hub"}, {Name: "builder-2", Parked: true}, {Name: "builder-3"}, {Name: "fixer", Effective: roster.Effective{Launcher: "superset"}},
		{Name: "adopted"}, {Name: "fresh"}, {Name: "unread"}, {Name: "bound"}, {Name: "gone"}, {Name: "parked-run", Parked: true}}
	obs := map[string]plan.Observed{
		"hub":        {Held: true, Session: "s1", Handle: spec.Handle{Launcher: "ssh"}, State: contract.Working},
		"builder-2":  {Session: "s2", State: contract.Exited},
		"builder-3":  {Held: true, Dead: true, Session: "s3", State: contract.StoppedUnexpectedly},
		"fixer":      {State: contract.Done},
		"adopted":    {Adopted: true, Session: "s5", State: contract.Idle},
		"fresh":      {State: contract.NotStarted},
		"unread":     {Held: true, State: contract.Unknown},
		"bound":      {BoundRuns: true, State: contract.Exited},
		"parked-run": {Held: true, Session: "s9", State: contract.Idle},
	}
	got := Sights(agents, obs, "tmux")
	want := []spec.AgentSight{
		{Agent: "hub", State: spec.AgentRunning, Session: "s1", Launcher: "ssh"},
		{Agent: "builder-2", State: spec.AgentParked, Session: "s2", Launcher: "tmux"},
		{Agent: "builder-3", State: spec.AgentStopped, Launcher: "tmux"},
		{Agent: "fixer", State: spec.AgentStopped, Launcher: "superset"},
		{Agent: "adopted", State: spec.AgentRunning, Session: "s5", Launcher: "tmux"},
		{Agent: "parked-run", State: spec.AgentRunning, Session: "s9", Launcher: "tmux"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("sights\n got %+v\nwant %+v", got, want)
	}
}
