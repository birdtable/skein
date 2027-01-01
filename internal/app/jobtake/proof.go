package jobtake

// A run of a command that proves a tier ([jobs.<name>.proves] in
// machine.toml): the clean tree it runs on, kept with its run, and the run it
// does not make where the job history already holds the same command's proof
// of that tree.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/proofline"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A TreeAt reads the tree of the clean worktree at dir: "" and why where it
// is not clean, and an error where it could not be read, never a tree.
type TreeAt func(ctx context.Context, dir string) (tree, why string, err error)

// CleanTree is the TreeAt a History with none reads through: git's, as the
// binary wires it. nil reads none, so no run proves anything.
var CleanTree TreeAt //nolint:gochecknoglobals // the binary's wiring, as cmd's EngineJobHistory

// provenWait bounds the read of the job history before a proving run: a run
// waits on nothing the Engine does, and one it can't read goes ahead (R9).
const provenWait = 2 * time.Second

// here is the worktree a job's run runs in: skein job's own working folder.
const here = "."

// Proven is whether the run of t's command, which proves tier ("" for none),
// is not made: where the job history already holds the same command's proof
// of the clean tree it would run on, it says when and by whom and is true.
// Otherwise t keeps the tier and the tree with its run, and at the release
// reads the tree again. again, a worktree that is not clean and a history
// that can't be read each let the run go ahead, the last two saying why.
func (t *Timer) Proven(ctx context.Context, tier string, again bool, tell func(string, ...any)) bool {
	if tier == "" {
		return false
	}
	tree, why := t.treeAt(ctx)
	t.proving(tier, tree, func() string { now, _ := t.treeAt(context.WithoutCancel(ctx)); return now })
	switch {
	case tree == "":
		tell("skein: this run proves no %s tier: %s\n", tier, why)
		return false
	case again:
		return false
	}
	rctx, cancel := context.WithTimeout(ctx, provenWait)
	defer cancel()
	r, ok, err := proofline.ProvenRun(rctx, t.h.Runs, spec.JobProofAsk{Machine: t.h.Machine, Tier: tier, Tree: tree, Command: t.command,
		Since: time.Now().Add(-proofline.Window)})
	switch {
	case err != nil:
		tell("skein: the job history was not read, so this %s run goes ahead: %v\n", tier, err)
		return false
	case !ok:
		return false
	}
	tell("skein: tree %s proven %s: this command exited 0 on it, the %s tier. Not run again; skein job --again %s -- … runs it anyway\n",
		tree, proofline.By(r), tier, t.job)
	return true
}

// proving has t record its run as one of a command that proves tier, on the
// clean tree tree ("" where the worktree was not clean). At the release the
// tree is read again by now, and a run whose tree changed, or whose worktree
// is no longer clean ("" from now), keeps no tree: it proves nothing.
func (t *Timer) proving(tier, tree string, now func() string) {
	t.tier, t.tree, t.treeNow = tier, tree, now
}

// treeAt is the tree of the clean worktree the run runs in, or "" and why.
func (t *Timer) treeAt(ctx context.Context) (tree, why string) {
	read := t.h.Tree
	if read == nil {
		read = CleanTree
	}
	if read == nil {
		return "", "this skein reads no worktree"
	}
	tree, why, err := read(ctx, here)
	if err != nil {
		return "", "its worktree was not read: " + err.Error()
	}
	return tree, why
}
