package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
)

// write writes text to a new file name in dir, and is its path.
func write(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// unbudgeted is each member or tier with no row in budgets, and each row that
// is neither.
func unbudgeted(ms []gatefile.Member, budgets map[string]gatefile.Budget) []string {
	var bad []string
	ids := []string{}
	for _, tier := range gatefile.Tiers() {
		ids = append(ids, "tier-"+tier)
	}
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	for _, id := range ids {
		if _, ok := budgets[id]; !ok {
			bad = append(bad, id+" has no row in gate/budgets.yaml")
		}
	}
	for id := range budgets {
		if !slices.Contains(ids, id) {
			bad = append(bad, "gate/budgets.yaml has a row for "+id+", which is no member and no tier")
		}
	}
	slices.Sort(bad)
	return bad
}

// Test 10 (#3450, R6): every member and every tier has a limit in
// gate/budgets.yaml, each with its reason, and a limit that rises fails the
// push unless the change file says why (#3088); one that falls needs nothing.
//
// What it costs when this fails: a member runs with no limit and grows
// unseen, or a limit is raised in a one-line change no reviewer reads.
func TestEveryLimitHasARowAndARiseNeedsItsReason(t *testing.T) {
	t.Parallel()
	ms, err := gatefile.Members(filepath.Join(root(t), "gate", "members.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	budgets, err := gatefile.Budgets(filepath.Join(root(t), "gate", "budgets.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range unbudgeted(ms, budgets) {
		t.Error(b)
	}
	if got := unbudgeted([]gatefile.Member{{ID: "ghost"}}, map[string]gatefile.Budget{"stray": {}}); len(got) != 2+len(gatefile.Tiers()) {
		t.Errorf("a ghost member and a stray row, with no tier rows: %v, want %d findings", got, 2+len(gatefile.Tiers()))
	}

	dir := t.TempDir()
	base := write(t, dir, "base.yaml", "format: 1\nbudgets:\n  - {id: lint, limit: 30, reason: \"a\"}\n  - {id: fmt, limit: 2, reason: \"b\"}\n")
	rose := write(t, dir, "rose.yaml", "format: 1\nbudgets:\n  - {id: lint, limit: 45, reason: \"a\"}\n  - {id: fmt, limit: 1, reason: \"b\"}\n")
	fell := write(t, dir, "fell.yaml", "format: 1\nbudgets:\n  - {id: lint, limit: 20, reason: \"a\"}\n  - {id: fmt, limit: 1, reason: \"b\"}\n")
	none := filepath.Join(dir, "none")
	said := filepath.Dir(write(t, dir, "said/unreleased/x.yaml", "body: |\n  budget lint: the linux run joins it\n"))
	cases := []struct {
		name, head, changes string
		want                int
	}{
		{"a limit that falls", fell, none, 0},
		{"a rise the change file explains", rose, said, 0},
		{"the control: a rise with no reason", rose, none, 1},
	}
	for _, c := range cases {
		var out bytes.Buffer
		if got := budgetRise(base, c.head, c.changes, &lines{w: &out}, &lines{w: io.Discard}); got != c.want {
			t.Errorf("%s: exit %d, want %d\n%s", c.name, got, c.want, out.String())
		}
	}
}

// Test 13 (#3393, #3450): a command parity golden that changes names its
// ticket in the change file; a change that touches no such golden needs none.
//
// What it costs when this fails: a golden is rewritten to pass and nobody can
// say which ticket meant the command to print something else.
func TestAParityGoldenThatChangedNamesItsTicket(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	named := filepath.Dir(write(t, dir, "named/unreleased/x.yaml", "body: plan prints its queue (#3393)\n"))
	register := filepath.Dir(write(t, dir, "register/unreleased/x.yaml", "body: as B-618 says\n"))
	bare := filepath.Dir(write(t, dir, "bare/unreleased/x.yaml", "body: plan prints its queue\n"))
	golden := parityTable + "plan.txt"
	cases := []struct {
		name, changes string
		paths         []string
		want          int
	}{
		{"a golden and an issue", named, []string{golden}, 0},
		{"a golden and a register row", register, []string{golden}, 0},
		{"no golden", bare, []string{"internal/plan/plan.go"}, 0},
		{"the control: a golden and no ticket", bare, []string{"internal/plan/plan.go", golden}, 1},
	}
	for _, c := range cases {
		var out bytes.Buffer
		if got := goldenTicket(c.changes, c.paths, &lines{w: &out}); got != c.want {
			t.Errorf("%s: exit %d, want %d\n%s", c.name, got, c.want, out.String())
		}
		if c.want == 1 && !strings.Contains(out.String(), golden) {
			t.Errorf("%s: the refusal does not name the golden:\n%s", c.name, out.String())
		}
	}
}
