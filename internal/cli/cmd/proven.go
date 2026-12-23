package cmd

// proven, whether the run logs hold an e2e agent's proof that the full verify ran on a tree.
// The pre-push hook asks it before the full check: a proven tree is not checked again. It only reads.

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/proofline"
	"github.com/birdtable/skein/internal/app/runlogs"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// ProvenOptions are proven's flags.
type ProvenOptions struct {
	File string
	Tree string
	// Hosted reads the forge's hosted proof of Tree, in the repo this clone's origin names, instead of the run
	// logs, and needs no roster.
	Hosted bool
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
	g := gitread.DefaultBranch{}
	if o.Hosted {
		return proofline.HostedHere(context.Background(), provenOut(), watch.WiredForge(), func(ctx context.Context) (string, error) { return g.Origin(ctx, ".") }, tree) //nolint:forbidigo // the command's own context, as proven's below
	}
	f, code := load(d, o.File)
	if f == nil {
		return code
	}
	return proven(f, tree, runlogs.SourceWith(d, g), func(ctx context.Context, sha string) (string, error) { return g.CommitTree(ctx, ".", sha) })
}

// provenOut is where proven's one line goes, which the hook and the release
// read: the run's stdout as it is, and a --json run's own.
func provenOut() io.Writer {
	out, _ := con.Passthrough()
	return out
}

// proven is Proven on the roster f, its run logs opened by open, a commit's tree by commitTree.
func proven(f *formation.Formation, tree string, open func(*formation.Formation, formation.Runs) (runlog.Source, error), commitTree func(context.Context, string) (string, error)) int {
	v, ok, refused, errs := runlogs.ProofOf(context.Background(), f, tree, reportNow().Add(-provenWindow), open, commitTree) //nolint:forbidigo // the command's own context, as hosted's above
	return proofline.Logs(provenOut(), tree, v, ok, refused, errs)
}
