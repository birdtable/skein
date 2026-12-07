package loop

import (
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// RoomRoundOf is what a round that read sights of agents says they take of
// the machine: a running one needs what limits, machine.toml's [memory],
// takes one start to need, else skein's flat guess.
func RoomRoundOf(project string, agents []plan.Agent, sights []spec.AgentSight, limits *spec.MemoryLimits, whole bool) spec.RoomRound {
	r := spec.RoomRound{Project: project, Whole: whole, Memory: guard.DefaultPerStart, Sights: sights}
	if limits != nil && limits.PerStart.Text != "" && limits.PerStart.OK {
		r.Memory = limits.PerStart.Bytes
	}
	for _, a := range agents {
		r.Roster = append(r.Roster, a.Name)
	}
	return r
}
