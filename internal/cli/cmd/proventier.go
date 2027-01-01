package cmd

// proven --tier, whether this machine's job history holds a green run that proves a tier on a tree
// ([jobs.<name>.proves] in machine.toml). A repo's own hook asks it before its tier. It only reads.

import (
	"context"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/proofline"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ProvenTier prints the run that proved tier on tree and exits 0, and ends failed when none did or
// when the job history could not be read: the caller runs its tier on either.
func ProvenTier(d paths.Dirs, tree, tier string) int {
	a := spec.JobProofAsk{Machine: agentrows.Machine(), Tier: tier, Tree: tree, Since: reportNow().Add(-proofline.Window)}
	return proofline.Tier(context.Background(), provenOut(), jobHistoryOf(d, "", 0).Runs, a) //nolint:forbidigo // the command's own context, as Proven's
}
