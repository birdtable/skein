package machine

// A machine cap and a memory floor from the machine's own cores and memory,
// for a machine.toml that names neither, so every start still checks a cap
// and the memory.

import (
	"fmt"
	"strings"

	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The rule's defaults: machine.toml's [memory] overrides
// each. On a 16 GB, 10-core Mac they give today's: up to 20 agents
// over a 2 GB free floor.
const (
	// AgentsPerCore is how many agents a core carries.
	AgentsPerCore = 2
	// PerAgent is the memory an agent is given above the floor.
	PerAgent = int64(700) << 20
	// FloorMin is the least memory kept free.
	FloorMin = int64(2) << 30
	// FloorFraction keeps a tenth of a larger machine's memory free.
	FloorFraction = 0.1
)

// Resolve is r with each field left at 0 set to its default.
func Resolve(r spec.DeriveRule) spec.DeriveRule {
	if r.PerAgent <= 0 {
		r.PerAgent = PerAgent
	}
	if r.FloorFraction <= 0 {
		r.FloorFraction = FloorFraction
	}
	if r.FloorMin <= 0 {
		r.FloorMin = FloorMin
	}
	if r.AgentsPerCore <= 0 {
		r.AgentsPerCore = AgentsPerCore
	}
	return r
}

// Derive is this machine's cap and floor, by the rule, and the cores and
// memory it read; unread, never 0, when either cannot be read.
func Derive(rule spec.DeriveRule) spec.Derived {
	cores, total, unread := size()
	return derive(cores, total, unread, rule)
}

// derive is the rule over cores and total bytes. Anything unread, a core
// count under 1 or no memory, is unread: no cap and no floor.
func derive(cores int, total int64, unread []string, rule spec.DeriveRule) spec.Derived {
	rule = Resolve(rule)
	d := spec.Derived{Cores: cores, RAM: total}
	switch {
	case len(unread) > 0:
		d.Unread = strings.Join(unread, "; ")
	case cores < 1:
		d.Unread = fmt.Sprintf("the core count read %d", cores)
	case total <= 0:
		d.Unread = "total memory read none"
	}
	if d.Unread != "" {
		return d
	}
	floor := max(rule.FloorMin, int64(float64(total)*rule.FloorFraction))
	byCores := rule.AgentsPerCore * cores
	byMemory := int((total - floor) / rule.PerAgent)
	limit := max(1, min(byCores, byMemory))
	d.Cap, d.Floor = &limit, &floor
	d.Why = fmt.Sprintf("cap %d, the lesser of %d agents a core over %d cores (%d) and one agent a %s over the %s above the floor (%d); floor %s, the more of %s and %.0f%% of %s",
		//nolint:gosec // G115: the rule's sizes are never negative, and the one difference is held at 0
		limit, rule.AgentsPerCore, cores, byCores, humanize.IBytes(uint64(rule.PerAgent)), humanize.IBytes(uint64(max(total-floor, 0))), byMemory, humanize.IBytes(uint64(floor)), humanize.IBytes(uint64(rule.FloorMin)), rule.FloorFraction*100, humanize.IBytes(uint64(total)))
	return d
}
