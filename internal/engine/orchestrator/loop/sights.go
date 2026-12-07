package loop

import (
	"cmp"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// Sights are agents as a round read them in obs, each by its name, on
// the launcher the roster names, launcher, where its own names none and no
// session names one. Running is a session its launcher holds alive, or one
// adopt bound that runs; parked is a park's hold; stopped is any other.
// An agent never started, or whose state was not read, has no sight (R5).
func Sights(agents []plan.Agent, obs map[string]plan.Observed, launcher string) []spec.AgentSight {
	var out []spec.AgentSight
	for _, a := range agents {
		o, ok := obs[a.Name]
		if !ok || o.State == contract.Unknown || o.State == contract.NotStarted || o.BoundRuns {
			continue
		}
		g := spec.AgentSight{Agent: a.Name, State: spec.AgentStopped, Launcher: cmp.Or(o.Handle.Launcher, a.Effective.LauncherOr(launcher))}
		switch {
		case o.Held && !o.Dead, o.Adopted && !o.AdoptedDown:
			g.State, g.Session = spec.AgentRunning, o.Session
		case a.Parked:
			g.State, g.Session = spec.AgentParked, o.Session
		}
		out = append(out, g)
	}
	return out
}
