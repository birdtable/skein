package loop

import (
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/plan"
)

// Configs is what a Host is given of agents: the effective
// config of each, in their order.
func Configs(agents []plan.Agent) []config.Effective {
	out := make([]config.Effective, 0, len(agents))
	for _, a := range agents {
		out = append(out, a.Effective)
	}
	return out
}
