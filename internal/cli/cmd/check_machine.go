package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// checkMachine says what check reads of the machine file m: each database's
// keeping rule, what each [jobs] rule catches in the clones, and the jobs'
// warnings; said, never a refusal.
func checkMachine(ctx context.Context, m spec.MachineFile, clones func(func(agent, repo, main, hooks string) bool), named func(agent string) bool) {
	mc := machineOf(m)
	con.Log("%s", mc.KeepingRule())
	said, warn := jobs.Catching(ctx, GitRead, mc.Jobs, clones)
	printEach(con.Note, "jobs  ", said)
	printEach(con.Attn, "warning: ", append(append(warn, jobs.CoreWarnings(mc)...), jobs.ProbeWarnings(mc, named)...))
}
