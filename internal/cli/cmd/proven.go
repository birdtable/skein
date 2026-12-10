package cmd

// proven, whether the run logs hold a proof of a tree: a proven verdict from an agent of
// kind e2e whose note says the full verify ran on it. The pre-push hook asks it before the
// full check: a proven tree is not checked again. It only reads.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ProvenOptions are proven's flags.
type ProvenOptions struct {
	File string
	Tree string
}

// provenWindow is how far back the run logs are read: a tree is pushed within days of its verify.
const provenWindow = 3 * 24 * time.Hour

// Proven prints the verdict that proved o.Tree and exits 0, ends failed when none did or when the
// run logs, or its commit in this clone, could not be read: the caller runs its check on either.
func Proven(d paths.Dirs, o ProvenOptions) int {
	tree := strings.TrimSpace(o.Tree)
	if len(tree) < 7 {
		return ending.As(ending.Usage, ui.Die("%q is not a tree hash: give seven to forty hex characters", o.Tree))
	}
	f, code := load(d, o.File)
	if f == nil {
		return code
	}
	g := gitread.DefaultBranch{}
	return proven(f, tree, runlog.SourceWith(d, g), func(ctx context.Context, sha string) (string, error) { return g.CommitTree(ctx, ".", sha) })
}

// proven is Proven on the roster f, its run logs opened by open, a commit's tree by commitTree.
func proven(f *formation.Formation, tree string, open func(*formation.Formation, formation.Runs) (runlog.Source, error), commitTree func(context.Context, string) (string, error)) int {
	v, ok, refused, errs := runlog.ProofOf(context.Background(), f, tree, reportNow().Add(-provenWindow), open, commitTree)
	if ok {
		fmt.Printf("tree %s proven by %s: %s %s at %s, run log %s, note: %s\n", tree, v.Agent, v.Verdict, v.Subject, v.SHA, v.Where, v.Note) //nolint:forbidigo // proven's one line, which the hook and the release read
		return 0
	}
	if len(errs) > 0 {
		fmt.Printf("tree %s not shown proven: %s unread\n", tree, strings.Join(errs, "; "))
		return ending.Code(ending.Failed)
	}
	fmt.Printf("tree %s not proven: %s\n", tree, refused)
	return ending.Code(ending.Failed)
}
