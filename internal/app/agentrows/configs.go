package agentrows

import (
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/plan"
)

// Configs is the effective config of each of agents, in their order.
func Configs(agents []plan.Agent) []config.Effective {
	out := make([]config.Effective, 0, len(agents))
	for _, a := range agents {
		out = append(out, a.Effective)
	}
	return out
}
