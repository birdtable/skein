package contract

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The three words a Proof's Verdict takes (D30).
const (
	VerdictPass   = "pass"
	VerdictFail   = "fail"
	VerdictUnread = "unread"
)

// A CICase is a CI and what the suite asks it: the CI reading runs the
// case gave it, among them runs that never concluded and runs that name no
// tree, each by its claim, so the suite can find their proofs.
type CICase struct {
	CI spec.CI
	// Unconcluded are the claims of the runs CI was given with no
	// conclusion: a check that never reported.
	Unconcluded []string
	// Treeless are the claims of the runs CI was given with no tree.
	Treeless []string
}

// CI checks spec.CI's proofs (D30), one subtest per promise: a
// verdict is pass, fail or unread; a run with no tree is unread; a check
// that never concluded is unread, never a pass; and a proof names its
// claim and its checker, and a verdict of pass or fail its evidence. Each
// promise reads a case of its own, so they run side by side. Paging and an
// unread source are Source's promises.
func CI(t *testing.T, factory func(*testing.T) CICase) {
	t.Helper()
	for _, p := range ciPromises() {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			c := factory(t)
			proofs, faults := allRuns(c.CI)
			if len(faults) == 0 {
				faults = p.check(c, proofs)
			}
			if len(faults) > 0 {
				t.Errorf("%d fault(s):\n%s", len(faults), strings.Join(faults, "\n"))
			}
		})
	}
}

// ciPromises are what CI asks, each a name and its check.
func ciPromises() []ciPromise {
	return []ciPromise{
		{"a verdict is pass, fail or unread", verdictWords},
		{"a run with no tree is unread", treelessUnread},
		{"a check that never concluded is unread, never a pass", unconcludedUnread},
		{"a proof names its claim, its checker and its evidence", namesItsParts},
	}
}

// allRuns is every proof ci reads, walked from "" to the end.
func allRuns(ci spec.CI) ([]spec.Proof, []string) {
	if ci == nil {
		return nil, []string{"the case has no CI"}
	}
	var out []spec.Proof
	cur := spec.Cursor("")
	for range walkLimit {
		page, next, err := ci.Runs(cur)
		if err != nil {
			return nil, []string{fmt.Sprintf("Runs(%q) of a readable CI: %v", cur, err)}
		}
		if len(page) == 0 {
			return out, nil
		}
		out = append(out, page...)
		if next == cur {
			return nil, []string{fmt.Sprintf("Runs(%q) returned %d and the same cursor", cur, len(page))}
		}
		cur = next
	}
	return nil, []string{fmt.Sprintf("Runs: %d pages and no end", walkLimit)}
}

// verdictWords: every verdict is one of the three words.
func verdictWords(_ CICase, proofs []spec.Proof) []string {
	var out []string
	for _, p := range proofs {
		if !slices.Contains([]string{VerdictPass, VerdictFail, VerdictUnread}, p.Verdict) {
			out = append(out, fmt.Sprintf("%q on tree %q: verdict %q is not pass, fail or unread", p.Claim, p.Tree, p.Verdict))
		}
	}
	return out
}

// treelessUnread: a proof with no tree is unread, and every run the case
// gave with no tree is read back as one.
func treelessUnread(c CICase, proofs []spec.Proof) []string {
	var out []string
	for _, p := range proofs {
		if p.Tree == "" && p.Verdict != VerdictUnread {
			out = append(out, fmt.Sprintf("%q names no tree and is %q, want unread", p.Claim, p.Verdict))
		}
	}
	return append(out, claimedUnread(c.Treeless, proofs, "with no tree")...)
}

// unconcludedUnread: every run the case gave with no conclusion is read
// back unread.
func unconcludedUnread(c CICase, proofs []spec.Proof) []string {
	return claimedUnread(c.Unconcluded, proofs, "with no conclusion")
}

// claimedUnread is a fault for each claim in claims whose proof is missing
// or not unread.
func claimedUnread(claims []string, proofs []spec.Proof, what string) []string {
	var out []string
	for _, claim := range claims {
		i := slices.IndexFunc(proofs, func(p spec.Proof) bool { return p.Claim == claim })
		switch {
		case i < 0:
			out = append(out, fmt.Sprintf("the run %s, %q, is not read back", what, claim))
		case proofs[i].Verdict != VerdictUnread:
			out = append(out, fmt.Sprintf("the run %s, %q, is %q, want unread", what, claim, proofs[i].Verdict))
		}
	}
	return out
}

// namesItsParts: every proof names its claim and its checker, and a pass
// or a fail points at its evidence.
func namesItsParts(_ CICase, proofs []spec.Proof) []string {
	var out []string
	for _, p := range proofs {
		switch {
		case p.Claim == "":
			out = append(out, fmt.Sprintf("a proof on tree %q names no claim", p.Tree))
		case p.Checker == "":
			out = append(out, fmt.Sprintf("%q names no checker", p.Claim))
		case p.Evidence == "" && (p.Verdict == VerdictPass || p.Verdict == VerdictFail):
			out = append(out, fmt.Sprintf("%q is %q with no evidence pointer", p.Claim, p.Verdict))
		}
	}
	return out
}

type ciPromise struct {
	name  string
	check func(CICase, []spec.Proof) []string
}
