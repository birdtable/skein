package repo

import (
	"path"
	"strings"
	"testing"
)

// changeFileOwed says whether a change carrying paths owes a change file (#3457): it changes
// the program skein ships, a .go file that is not a test and not under internal/tooling, and
// adds no change file under .changes/unreleased, no batched version, and no .changes/none
// marker, the file that says, with a line of reason, that the change needs none.
func changeFileOwed(paths []string) bool {
	code, noted := false, false
	for _, p := range paths {
		switch {
		case strings.HasPrefix(p, ".changes/unreleased/") && strings.HasSuffix(p, ".yaml"),
			strings.HasPrefix(p, ".changes/none/"),
			path.Dir(p) == ".changes" && strings.HasPrefix(path.Base(p), "v") && strings.HasSuffix(p, ".md"):
			noted = true
		case strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") &&
			!strings.HasPrefix(p, "internal/tooling/") && !strings.Contains(p, "/testdata/"):
			code = true
		}
	}
	return code && !noted
}

// The rule above, against the changes it must hold and pass.
func TestTheChangeFileRuleHoldsOnlyProgramCode(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		paths []string
		owed  bool
	}{
		{"program code alone", []string{"internal/plan/apply.go"}, true},
		{"program code and a change file", []string{"internal/plan/apply.go", ".changes/unreleased/20261203-120000.yaml"}, false},
		{"program code marked as needing none", []string{"cmd/skein/main.go", ".changes/none/3457.md"}, false},
		{"program code in a release's batch", []string{"internal/plan/apply.go", ".changes/v0.2.3.md", "CHANGELOG.md"}, false},
		{"tests alone", []string{"internal/plan/apply_test.go", "internal/plan/testdata/x/y.go"}, false},
		{"tooling alone", []string{"internal/tooling/repo/x.go"}, false},
		{"docs alone", []string{"AGENTS.md", "docs/register/B-001.md"}, false},
		{"a change file that is not yaml", []string{"internal/plan/apply.go", ".changes/unreleased/notes.txt"}, true},
	} {
		if got := changeFileOwed(c.paths); got != c.owed {
			t.Errorf("%s: owed %v, want %v", c.name, got, c.owed)
		}
	}
}
