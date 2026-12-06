package authority

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type (
	level       = Level
	requirement = Requirement
)

const (
	everyProof = EveryProof
	aPerson    = Operator
)

// builders are what TestRequired holds: the reference, which fixes the
// table, and Required.
var builders = map[string]func(level) requirement{
	"reference": referenceRequired,
	"Required":  func(l level) requirement { return Required(l, Context{}) },
}

// referenceRequired is the table's rule as plainly as it can be written: a
// level asks for what its table names, and the base level for everything.
func referenceRequired(l level) requirement {
	if l.Base {
		return requirement{Proofs: []string{everyProof}, Checker: true, Approvers: []string{aPerson}}
	}
	return requirement{Proofs: l.Prove, Checker: l.IndependentCheck, Approvers: l.Approve, ReviewBudget: l.ReviewBudget}
}

// levels are the four the table holds: the base level, the steward-checked
// level of the ticket's example, and testdata/levels.toml's two in
// facts/roster/read, supervised and trusted.
var levels = []level{
	{Name: "base", Base: true},
	{Name: "steward-checked", Prove: []string{"tests"}, IndependentCheck: true, Approve: []string{"steward"}},
	{Name: "supervised", Approve: []string{"hub"}, Prove: []string{"go", "race", "accept"}, IndependentCheck: true, ReviewBudget: 30 * time.Minute},
	{Name: "trusted", Approve: []string{"hub", "shop-lead"}, Prove: []string{"go"}, ReviewBudget: 2 * time.Hour},
}

// render is the table as testdata/required.golden holds it: each level,
// then what it requires, one line each.
func render(req func(level) requirement) string {
	list := func(s []string) string {
		if len(s) == 0 {
			return "(none)"
		}
		return strings.Join(s, ", ")
	}
	var b strings.Builder
	for _, l := range levels {
		r := req(l)
		checker, budget := "no", "(no budget)"
		if r.Checker {
			checker = "yes, by a party other than the builder"
		}
		if r.ReviewBudget > 0 {
			budget = r.ReviewBudget.String()
		}
		fmt.Fprintf(&b, "%s\n  proofs     %s\n  checker    %s\n  approvers  %s\n  review in  %s\n", l.Name, list(r.Proofs), checker, list(r.Approvers), budget)
	}
	return b.String()
}

// Four levels give the requirement sets the golden table holds: a level
// asks for the proofs, the checker and the approvers its table names, with
// its review budget, and the base level asks for everything, every proof,
// an independent check and a person's approval. Each builder is held to
// the table.
//
// What it costs when this fails: a change at the supervised level lands
// without the race proof, or an agent no level was given is held to
// nothing instead of everything.
func TestRequired(t *testing.T) {
	p := filepath.Join("testdata", "required.golden")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(p, []byte(render(referenceRequired)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p) //nolint:gosec // the package's own testdata
	if err != nil {
		t.Fatal(err)
	}
	for name, req := range builders {
		t.Run(name, func(t *testing.T) {
			if got := render(req); got != string(want) {
				t.Errorf("the requirement table:\n%s\nwant (testdata/required.golden):\n%s", got, want)
			}
		})
	}
}
