package spec

import "context"

// A HostedProof is the green hosted run that proved a git tree: the run, as the forge records
// it, and the commit it ran on.
type HostedProof struct {
	Run CIRun
	// Commit is the full sha of the commit the run was made for, whose tree is the proved one.
	Commit string
}

// A TreeProofs says whether the forge holds a hosted proof of a tree. It only reads.
//
//nolint:iface // a forge that can also read proofs: the callers ask a spec.Forge for it
type TreeProofs interface {
	// HostedProof is the proof of tree, 40 hex characters, in repo, owner/name: the green run of
	// the repo's own test workflow, from a drain's pull request or the merge queue, that holds the
	// tree's proved-tree artifact. ok is false when none does; a read that could not be made is an
	// error, never a no (R5), and the caller treats both as unproven.
	HostedProof(ctx context.Context, repo, tree string) (p HostedProof, ok bool, err error)
}
