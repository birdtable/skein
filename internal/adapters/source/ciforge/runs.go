// Package ciforge is the first CI source (D30): a
// commit's check runs on its forge, read as proofs. Each run is a proof
// whose claim is the check's name, whose verdict is its conclusion, whose
// checker is the forge's repo and whose evidence is the run's URL, on the
// tree of the commit the run names.
//
// It runs no program (R8): the runs come through Checks, which the wiring
// fills with the forge's one reader (spec.Forge's Checks), and the tree
// through Tree, which it fills with internal/adapters/gitread's CommitTree.
// A run that did not conclude pass or fail, cancelled and skipped among
// them, is unread, never a pass nor a fail (R5), and so is a run whose tree
// could not be read.
package ciforge

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The three words a proof's verdict takes (D30).
const (
	Pass   = "pass"
	Fail   = "fail"
	Unread = "unread"
)

// Runs reads one commit's check runs as proofs: a spec.CI.
type Runs struct {
	// Repo is the forge's repo, owner/name, and SHA the commit read.
	Repo, SHA string
	// Clone is the clone whose objects hold the commit, where Tree reads it.
	Clone string
	// Checks are the check runs on a repo's ref: the forge's reader.
	Checks func(ctx context.Context, repo, ref string) ([]spec.Check, error)
	// Tree is the tree of the commit rev names in the clone at dir:
	// gitread's CommitTree.
	Tree func(ctx context.Context, dir, rev string) (string, error)
	// Ctx bounds the reads; nil is context.Background.
	Ctx context.Context //nolint:containedctx // Runs' signature is the CI's, which takes none
}

// The CI is read whole in one page: its cursor is the commit once read.
var _ spec.CI = (*Runs)(nil)

// Runs returns the commit's proofs from cursor "", and none from the
// cursor it returns, the commit read. Runs the forge could not list are
// ErrUnread, never an empty page; any other cursor is too.
func (r *Runs) Runs(cursor spec.Cursor) ([]spec.Proof, spec.Cursor, error) {
	done := spec.Cursor(r.SHA)
	switch {
	case r.SHA == "":
		return nil, cursor, fmt.Errorf("%w: no commit to read %s's checks on", spec.ErrUnread, r.Repo)
	case cursor == done:
		return nil, cursor, nil
	case cursor != "":
		return nil, cursor, fmt.Errorf("%w: cursor %q is not %s's commit %s", spec.ErrUnread, cursor, r.Repo, r.SHA)
	case r.Checks == nil:
		return nil, cursor, fmt.Errorf("%w: no reader of %s's checks", spec.ErrUnread, r.Repo)
	}
	ctx := r.Ctx
	if ctx == nil {
		ctx = context.Background() //nolint:forbidigo // go.concurrency.1: the CI's Runs takes no context; a caller bounds it through Ctx
	}
	checks, err := r.Checks(ctx, r.Repo, r.SHA)
	if err != nil {
		return nil, cursor, fmt.Errorf("%w: %s's checks on %s: %w", spec.ErrUnread, r.Repo, r.SHA, err)
	}
	trees := map[string]string{}
	out := make([]spec.Proof, 0, len(checks))
	for _, c := range checks {
		commit := c.HeadSHA
		if commit == "" {
			commit = r.SHA
		}
		tree, read := trees[commit]
		if !read {
			tree = r.treeOf(ctx, commit)
			trees[commit] = tree
		}
		p := spec.Proof{Tree: tree, Claim: c.Name, Verdict: Verdict(c.Conclusion), Checker: "forge:" + r.Repo, Evidence: c.DetailsURL}
		if p.Evidence == "" {
			p.Evidence = r.Repo + "@" + commit + " check " + c.Name // the forge's own record of the run
		}
		if tree == "" {
			p.Verdict = Unread // a proof on no known tree proves nothing
		}
		out = append(out, p)
	}
	return out, done, nil
}

// treeOf is commit's tree, "" where it could not be read.
func (r *Runs) treeOf(ctx context.Context, commit string) string {
	if r.Tree == nil {
		return ""
	}
	tree, err := r.Tree(ctx, r.Clone, commit)
	if err != nil {
		return ""
	}
	return tree
}

// Verdict is a check run's conclusion as a proof's verdict: success is a
// pass; failure, timed_out and startup_failure are a fail; anything else,
// cancelled, skipped, neutral, action_required, stale, or no conclusion
// because the run has not ended, is unread.
func Verdict(conclusion string) string {
	switch conclusion {
	case "success":
		return Pass
	case "failure", "timed_out", "startup_failure":
		return Fail
	}
	return Unread
}
