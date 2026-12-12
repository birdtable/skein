package cmd

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// checkMachine says what check reads of the machine file m: each database's
// keeping rule, what each [jobs] rule catches in the clones, and the jobs'
// warnings; said, never a refusal.
func checkMachine(ctx context.Context, m spec.MachineFile, clones func(func(agent, repo, main, hooks string) bool), named func(agent string) bool) {
	mc := machineOf(m)
	con.Log("%s", mc.KeepingRule())
	said, warn := jobs.Catching(ctx, GitRead, mc.Jobs, clones)
	printEach(con.Note, "jobs  ", said)
	printEach(con.Attn, "warning: ", append(append(warn, jobs.CoreWarnings(mc)...), plan.ProbeWarnings(m, named)...))
	// machine.toml is the whole machine's: another project's roster may name
	// the agent, so a probe this roster does not name is a warning, never a refusal.
	var lonely []string
	for _, p := range mc.Probes {
		if p.Agent != "" && !named(p.Agent) {
			lonely = append(lonely, fmt.Sprintf("probe %s tells %s, which this roster does not name, so a failure of it is told to no one here", p.Name, p.Agent))
		}
	}
	printEach(con.Attn, "warning: ", lonely)
}
