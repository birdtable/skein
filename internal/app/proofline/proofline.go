// Package proofline is the one line skein proven writes, for a tree proved by the run logs or by the
// forge's hosted run, and whether it is a proof.
package proofline

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hosted is skein proven's one line for tree by the forge's own record, and whether it is a
// proof: the green drain or merge-queue run of repo's test workflow that holds the tree's
// proved-tree artifact. A tree the forge holds none for, a read that failed and a forge that reads
// no proofs are no proof, each saying which, so the caller runs its check (R9).
func hosted(ctx context.Context, forge spec.Forge, repo, tree string) (line string, proven bool) {
	t, can := forge.(spec.TreeProofs)
	if !can {
		return fmt.Sprintf("tree %s not shown proven: the forge was not read", tree), false
	}
	p, ok, err := t.HostedProof(ctx, repo, tree)
	switch {
	case err != nil:
		return fmt.Sprintf("tree %s not shown proven: %s unread: %v", tree, repo, err), false
	case !ok:
		return fmt.Sprintf("tree %s not proven: %s holds no green hosted proof of it", tree, repo), false
	}
	return fmt.Sprintf("tree %s proven by hosted run %s of %s at %s: %s", tree, p.Run.ID, repo, p.Commit, p.Run.URL), true
}

// logs is skein proven's one line for tree from ProofOf's answer, and whether it is a proof:
// the verdict that proved it, the run logs that could not be read, or why none did.
func logs(tree string, v runlog.Verdict, ok bool, refused string, errs []string) (line string, proven bool) {
	switch {
	case ok:
		return fmt.Sprintf("tree %s proven by %s: %s %s at %s, run log %s, note: %s", tree, v.Agent, v.Verdict, v.Subject, v.SHA, v.Where, v.Note), true
	case len(errs) > 0:
		return fmt.Sprintf("tree %s not shown proven: %s unread", tree, strings.Join(errs, "; ")), false
	}
	return fmt.Sprintf("tree %s not proven: %s", tree, refused), false
}

// Hosted writes the line for tree by the forge's own record to w and ends 0 for a proof and failed
// for none: the green drain or merge-queue run of repo's test workflow that holds the tree's
// proved-tree artifact. A tree the forge holds none for, a read that failed and a forge that reads
// no proofs are no proof, each saying which, so the caller runs its check (R9).
func Hosted(ctx context.Context, w io.Writer, forge spec.Forge, repo, tree string) int {
	return write(w)(hosted(ctx, forge, repo, tree))
}

// HostedHere is Hosted for the repo origin names, which remote reads from the clone's own config.
// An origin that cannot be read is no proof, saying so (R9).
func HostedHere(ctx context.Context, w io.Writer, forge spec.Forge, remote func(context.Context) (string, error), tree string) int {
	repo, err := remote(ctx)
	if err != nil {
		return write(w)(fmt.Sprintf("tree %s not shown proven: the origin unread: %v", tree, err), false)
	}
	return Hosted(ctx, w, forge, repo, tree)
}

// Logs writes the line for tree from the run logs' answer (runlog.ProofOf) to w and ends as Hosted does.
func Logs(w io.Writer, tree string, v runlog.Verdict, ok bool, refused string, errs []string) int {
	return write(w)(logs(tree, v, ok, refused, errs))
}

// write is the writer of one line that ends 0 for a proof and failed otherwise.
func write(w io.Writer) func(string, bool) int {
	return func(line string, proven bool) int {
		_, _ = fmt.Fprintln(w, line) //nolint:errcheck // a closed stdout leaves the exit code as the verdict
		if proven {
			return ending.Code(ending.Done)
		}
		return ending.Code(ending.Failed)
	}
}
