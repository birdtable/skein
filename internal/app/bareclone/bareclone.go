// Package bareclone finds the fleet clones a repo's own hook or test wrote
// bare (a work tree with core.bare=true) and sets them right.
package bareclone

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// Clones are the clones, each once, that have a work tree and
// core.bare=true (gitread.BareWithWorkTree).
func Clones(ctx context.Context, w workspace.GitWrite, clones []string) []string {
	var out []string
	for _, c := range clones {
		if w != nil && !slices.Contains(out, c) && w.Flipped(ctx, c) {
			out = append(out, c)
		}
	}
	return out
}

// Lines are the findings of Clones, one line each, as status's "not
// synced" and doctor's warnings say them: the clone, what wrote it, and the
// repair, which the round makes itself where it runs with --apply.
func Lines(ctx context.Context, w workspace.GitWrite, clones []string) []string {
	var out []string
	for _, c := range Clones(ctx, w, clones) {
		out = append(out, workspace.BareLine(c))
	}
	return out
}

// Planned are the lines the plan shows before a round repairs anything:
// each flipped clone and the one key that will be set back.
func Planned(ctx context.Context, w workspace.GitWrite, clones []string) []string {
	var out []string
	for _, c := range Clones(ctx, w, clones) {
		out = append(out, fmt.Sprintf("set core.bare back to false in %s: a hook or test running git init under the push's GIT_DIR wrote it bare, and the phase read of every lane fails until it is set back", c))
	}
	return out
}

// Repair sets each flipped clone back to core.bare=false through w, that
// one key and nothing else, each clone read again just before its write,
// and logs each repair to project's ledger with its reason. A clone whose
// config.lock another git holds is left for a later round and named, and
// never has its lock removed. It returns what it repaired and what it left.
func Repair(ctx context.Context, w workspace.GitWrite, d paths.Dirs, project, by string, clones []string) (repaired, left []string) {
	for _, c := range Clones(ctx, w, clones) {
		if !w.Flipped(ctx, c) { // read again just before the write
			continue
		}
		line := fmt.Sprintf("set core.bare back to false in %s, a work tree that a hook or test running git init under the push's GIT_DIR had written bare", c)
		if err := step.Act(ctx, func(ctx context.Context) error { // the repair and its line are one act: neither is left without the other
			if err := w.UnflipBare(ctx, c, workspace.BareLock(c)); err != nil {
				return err
			}
			_ = ledger.AppendDone(ctx, d, ledger.Line{Project: project, Action: ledger.BareRepaired, Reason: line, By: by}) //nolint:errcheck // a lost line is lost; the fleet worker's log has it
			return nil
		}); err != nil {
			why := err.Error()
			if errors.Is(err, workspace.ErrLocked) {
				why += ", the repair is tried at a later round"
			}
			left = append(left, fmt.Sprintf("%s: the repair failed: %s", workspace.BareLine(c), why))
			continue
		}
		repaired = append(repaired, line)
	}
	return repaired, left
}
