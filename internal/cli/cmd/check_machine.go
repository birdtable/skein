package cmd

import (
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// checkMachine says what check reads of the machine file m: each database's
// keeping rule, what each [jobs] rule catches among the jobs' examples, and
// the jobs' warnings; said, never a refusal.
func checkMachine(m spec.MachineFile) {
	mc := machineOf(m)
	con.Log("%s", mc.KeepingRule())
	said, warn := jobs.Catching(mc.Jobs)
	printEach(con.Note, "jobs  ", said)
	printEach(con.Attn, "warning: ", append(warn, jobs.CoreWarnings(mc)...))
}
