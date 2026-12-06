package contract

import (
	"testing"

	"github.com/birdtable/skein/internal/adapters/source/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ciRun is one run as a CI reports it, before an adapter reads it: a
// conclusion of "" is a check that never reported.
type ciRun struct {
	tree, claim, conclusion string
}

// ciRuns are the runs the case's CI reports: a pass, a fail, one that
// never concluded and a pass that names no tree.
func ciRuns() []ciRun {
	return []ciRun{
		{"tree-a", "make check", "success"},
		{"tree-a", "make race", "failure"},
		{"tree-b", "make check", ""},
		{"", "make accept", "success"},
	}
}

// verdictOf is the fake adapter's reading of a run: success is a pass,
// failure a fail, and a run with no tree or no conclusion unread.
func verdictOf(r ciRun) string {
	switch {
	case r.tree == "":
		return VerdictUnread
	case r.conclusion == "success":
		return VerdictPass
	case r.conclusion == "failure":
		return VerdictFail
	}
	return VerdictUnread
}

// ciCase is the fake holding ciRuns as read by read, two to a page.
func ciCase(read func(ciRun) string) func(*testing.T) CICase {
	return func(*testing.T) CICase {
		s := &fake.Source{Page: 2}
		for _, r := range ciRuns() {
			s.Proofs = append(s.Proofs, spec.Proof{Tree: r.tree, Claim: r.claim + " on " + r.tree, Verdict: read(r),
				Checker: "box", Evidence: "example.com/runs/" + r.claim})
		}
		return CICase{CI: s, Unconcluded: []string{"make check on tree-b"}, Treeless: []string{"make accept on "}}
	}
}

// #1943: the suite every CI is held to, run against the fake.
//
// What it costs when this fails: a CI adapter decides on its own what a
// run that never reported is, and a missing check reads as a pass.
func TestCI(t *testing.T) {
	t.Parallel()
	CI(t, ciCase(verdictOf))
	t.Run("fails an adapter", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, promise string
			read          func(ciRun) string
		}{
			{"that reports pass for a run with no conclusion", "a check that never concluded is unread, never a pass", func(r ciRun) string {
				if r.conclusion == "" {
					return VerdictPass
				}
				return verdictOf(r)
			}},
			{"that passes a run with no tree", "a run with no tree is unread", func(r ciRun) string {
				if r.tree == "" {
					return VerdictPass
				}
				return verdictOf(r)
			}},
			{"that writes the CI's own word", "a verdict is pass, fail or unread", func(r ciRun) string {
				if r.conclusion == "failure" {
					return r.conclusion
				}
				return verdictOf(r)
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				c := ciCase(tc.read)(t)
				proofs, faults := allRuns(c.CI)
				if len(faults) > 0 {
					t.Fatal(faults)
				}
				for _, p := range ciPromises() {
					if p.name == tc.promise && len(p.check(c, proofs)) == 0 {
						t.Errorf("promise %q passed a faulty adapter", p.name)
					}
				}
			})
		}
	})
	t.Run("fails a proof missing its parts", func(t *testing.T) {
		t.Parallel()
		for _, p := range []spec.Proof{{Tree: "t", Verdict: VerdictPass, Checker: "box", Evidence: "e"},
			{Tree: "t", Claim: "c", Verdict: VerdictPass, Evidence: "e"}, {Tree: "t", Claim: "c", Verdict: VerdictFail, Checker: "box"}} {
			if len(namesItsParts(CICase{}, []spec.Proof{p})) == 0 {
				t.Errorf("%+v passed", p)
			}
		}
	})
}
