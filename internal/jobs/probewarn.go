package jobs

import (
	"fmt"

	"github.com/birdtable/skein/internal/domain/roster"
)

// ProbeWarnings are the machine's [[probe]]s whose agent the roster does not
// name: machine.toml is the whole machine's, so another project's roster may
// name it, and each is a warning, never a refusal.
func ProbeWarnings(mc roster.Machine, named func(agent string) bool) []string {
	var out []string
	for _, p := range mc.Probes {
		if p.Agent != "" && !named(p.Agent) {
			out = append(out, fmt.Sprintf("probe %s tells %s, which this roster does not name, so a failure of it is told to no one here", p.Name, p.Agent))
		}
	}
	return out
}
