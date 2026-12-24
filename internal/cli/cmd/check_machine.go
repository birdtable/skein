package cmd

import (
	"slices"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// checkMachine says what check reads of the machine file m: each database's
// keeping rule, what each [jobs] rule catches among the jobs' examples, and
// the jobs' warnings; said, never a refusal.
func checkMachine(m *roster.Machine, named func(agent string) bool) {
	mc := machineOf(m)
	con.Log("%s", mc.KeepingRule())
	said, warn := jobs.Catching(mc.Jobs)
	printEach(con.Note, "jobs  ", append(said, jobs.OutsideJobs(mc.Jobs)...))
	printEach(con.Attn, "warning: ", ui.Fold(slices.Concat(warn, jobs.IgnoredEnv(mc.Jobs), jobs.CoreWarnings(mc), jobs.ProbeWarnings(mc, named))))
}
