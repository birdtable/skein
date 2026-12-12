package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// bareClones are the clones of clones, each once, that have a work tree and
// core.bare=true (gitread.BareWithWorkTree).
func bareClones(ctx context.Context, clones []string) []string {
	var out []string
	for _, c := range clones {
		if !slices.Contains(out, c) && gitread.BareWithWorkTree(ctx, c) {
			out = append(out, c)
		}
	}
	return out
}

// bareLines are the findings of bareClones, one line each, as status's
// "not synced" and doctor's warnings say them: the clone, what wrote it,
// and the repair, which the watch makes itself where it runs with --apply.
func bareLines(ctx context.Context, clones []string) []string {
	var out []string
	for _, c := range bareClones(ctx, clones) {
		out = append(out, gitread.BareLine(c))
	}
	return out
}

// bareRepair is the watch's step on f's clones, each read again just
// before its write: a clone with a work tree and core.bare=true, which a
// repo's own hook or test wrote, is set back to core.bare=false through
// GitWrite, that one key and nothing else, and each repair is logged to the
// ledger with its reason, for the lead to read. One whose config.lock another
// git holds is left for a later round and named, and never has its lock
// removed. It returns what it repaired, one line a clone, and what it could
// not.
func bareRepair(ctx context.Context, d paths.Dirs, f *formation.Formation, by string) (repaired, left []string) {
	return repairBare(ctx, d, f.Project, by, cloneDirs(d, f))
}

// repairBare is bareRepair over clones, for project's ledger.
func repairBare(ctx context.Context, d paths.Dirs, project, by string, clones []string) (repaired, left []string) {
	for _, c := range bareClones(ctx, clones) {
		if GitWrite == nil {
			left = append(left, gitread.BareLine(c)+": no git writer is wired")
			continue
		}
		if !gitread.BareWithWorkTree(ctx, c) { // read again just before the write
			continue
		}
		if err := GitWrite.UnflipBare(ctx, c, gitread.BareLock(c)); err != nil {
			why := err.Error()
			if errors.Is(err, workspace.ErrLocked) {
				why += ", the repair is tried at a later round"
			}
			left = append(left, fmt.Sprintf("%s: the repair failed: %s", gitread.BareLine(c), why))
			continue
		}
		line := fmt.Sprintf("set core.bare back to false in %s, a work tree that a hook or test running git init under the push's GIT_DIR had written bare", c)
		_ = ledger.Append(d, ledger.Line{Project: project, Action: ledger.BareRepaired, Reason: line, By: by}) //nolint:errcheck,contextcheck // a lost line is lost; the fleet worker's log has it; ledger.Append is the surface's baselined call; the line takes ctx when it goes through the application (7.7 rule 7)
		repaired = append(repaired, line)
	}
	return repaired, left
}
