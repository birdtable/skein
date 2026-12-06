package gatefile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The gate files are one row a line, each a flow mapping, and Parse reads
// that and nothing else: a key's value, a quoted one with its commas, a
// list's items.
//
// What it costs when this fails: a members file a person reads one way and
// the gate reads another, or a row hatch budget's pattern cannot find.
func TestParseReadsOneRowALine(t *testing.T) {
	t.Parallel()
	rows, err := Parse("# a comment\nformat: 1\n\nmembers:\n  - {id: lint, os: [darwin, linux], reason: \"a, b: c\", net: false}\n", "members")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %v, want one", rows)
	}
	r := rows[0]
	if r.Line != 5 || r.Str("id") != "lint" || r.Str("reason") != "a, b: c" || r.Str("net") != "false" ||
		!slices.Equal(r.List("os"), []string{"darwin", "linux"}) {
		t.Errorf("row = %+v", r)
	}
}

// A file outside the shape is refused with its line: a row over two lines, a
// format the reader does not know, a row outside the list, or no format.
//
// What it costs when this fails: a gate file in a shape the reader half
// understands, and a member that silently is not one.
func TestParseRefusesAnotherShapeByItsLine(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ text, want string }{
		"a row over two lines": {"format: 1\nmembers:\n  - id: lint\n    kind: lint\n", "line 3"},
		"another format":       {"format: 2\nmembers:\n", "line 1"},
		"a row before its key": {"format: 1\n  - {id: lint}\nmembers:\n", "line 2"},
		"no format":            {"members:\n  - {id: lint}\n", "no format"},
	} {
		if _, err := Parse(c.text, "members"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one naming %q", name, err, c.want)
		}
	}
}

// write is a file of text in a folder of the test's.
func write(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.yaml")
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A member has an id, a kind, a run, a known tier, a system and a cost; each
// one missing is refused by its line. In is a tier's members and every
// earlier tier's, and on-demand's alone.
//
// What it costs when this fails: a member no tier runs because its tier is
// misspelled, or a release that leaves out what a push runs.
func TestMembersAreWholeAndATierRunsTheTiersBeforeIt(t *testing.T) {
	t.Parallel()
	ms, err := Members(write(t, "format: 1\nmembers:\n"+
		"  - {id: fmt, tier: pre-commit, kind: format, run: fmt, cost: 1, os: [darwin]}\n"+
		"  - {id: lint, tier: pre-push, kind: lint, run: lint, cost: 30, weight: 2, os: [darwin], full: true}\n"+
		"  - {id: race, tier: release, kind: tests, run: race, cost: 90, os: [linux]}\n"+
		"  - {id: cover, tier: on-demand, kind: tests, run: cover, cost: 9, os: [linux]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if ms[0].Weight != 1 || ms[1].Weight != 2 || !ms[1].Full || ms[0].Full {
		t.Errorf("weights and full: %+v", ms)
	}
	ids := func(ms []Member) []string {
		var s []string
		for _, m := range ms {
			s = append(s, m.ID)
		}
		return s
	}
	for tier, want := range map[string][]string{
		"pre-commit": {"fmt"}, "pre-push": {"fmt", "lint"}, "release": {"fmt", "lint", "race"}, "on-demand": {"cover"},
	} {
		if got := ids(In(ms, tier)); !slices.Equal(got, want) {
			t.Errorf("In(%s) = %v, want %v", tier, got, want)
		}
	}
	for name, row := range map[string]string{
		"no run":      "{id: x, tier: pre-push, kind: lint, cost: 1, os: [darwin]}",
		"a tier":      "{id: x, tier: push, kind: lint, run: x, cost: 1, os: [darwin]}",
		"no os":       "{id: x, tier: pre-push, kind: lint, run: x, cost: 1}",
		"a cost of 0": "{id: x, tier: pre-push, kind: lint, run: x, cost: 0, os: [darwin]}",
	} {
		if _, err := Members(write(t, "format: 1\nmembers:\n  - "+row+"\n")); err == nil || !strings.Contains(err.Error(), "line 3") {
			t.Errorf("%s: err = %v, want one naming line 3", name, err)
		}
	}
}

// A budget has an id, a limit above 0 and a reason, and no unit has two.
//
// What it costs when this fails: a limit with no reason, which nobody can
// lower or defend, or two limits for one member and the gentler one read.
func TestABudgetHasALimitAndAReason(t *testing.T) {
	t.Parallel()
	b, err := ParseBudgets("format: 1\nbudgets:\n  - {id: lint, limit: 2.5, reason: \"why\"}\n")
	if err != nil || b["lint"].Limit != 2.5 || b["lint"].Reason != "why" {
		t.Fatalf("budgets = %v, %v", b, err)
	}
	for name, rows := range map[string]string{
		"no reason":    "  - {id: lint, limit: 2}\n",
		"a limit of 0": "  - {id: lint, limit: 0, reason: \"why\"}\n",
		"twice":        "  - {id: lint, limit: 2, reason: \"a\"}\n  - {id: lint, limit: 3, reason: \"b\"}\n",
	} {
		if _, err := ParseBudgets("format: 1\nbudgets:\n" + rows); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
