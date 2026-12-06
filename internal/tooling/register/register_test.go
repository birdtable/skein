package register

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The gate: every row in the repo's register is whole, and they are all
// there is.
func TestEveryRowInTheRegisterIsWhole(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "docs", "register")
	rows, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 426 {
		t.Fatalf("%d rows; the register holds 426", len(rows))
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if id, ok := strings.CutSuffix(e.Name(), ".md"); e.Name() != "README.md" && (!ok || !idName.MatchString(id)) {
			t.Errorf("%s is in the register's folder and is neither a row nor its index", e.Name())
		}
	}
}

func TestARowThatIsNotWholeIsRefused(t *testing.T) {
	const pr = "([#6](https://github.com/acme/skein/pull/6))"
	for name, c := range map[string]struct{ id, text, want string }{
		"another id":      {"B-014", "# B-015 · open\n\nIt broke.\n\n**Fixed by:** nothing yet\n", "names B-015"},
		"no state":        {"B-014", "# B-014 · gone\n\nIt broke.\n\n**Fixed by:** nothing yet\n", "not a state"},
		"no paragraph":    {"B-014", "# B-014 · open\n\n**Fixed by:** nothing yet\n", "three blocks"},
		"a gap's label":   {"G-090", "# G-090 · named\n\nIt is missing.\n\n**Fixed by:** nothing\n", `"**Where:** "`},
		"fixed, unlinked": {"B-014", "# B-014 · fixed\n\nIt broke.\n\n**Fixed by:** `TestIt`\n", "links its pull request"},
		"a placeholder":   {"B-014", "# B-014 · fixed\n\nIt broke.\n\n**Fixed by:** `TestIt` (PR_LINK) ([#6](https://github.com/acme/skein/pull/6))\n", "left beside the link"},
		"two paragraphs":  {"B-014", "# B-014 · open\n\nIt broke.\nTwice.\n\n**Fixed by:** nothing yet\n", "one line each"},
	} {
		if _, err := Parse(c.id, c.text); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	for _, by := range []string{"`TestIt` " + pr, "`TestIt` (PR_LINK)", "`TestIt` ([e4cdfeb](https://github.com/acme/skein/commit/e4cdfeb))"} {
		if _, err := Parse("B-014", "# B-014 · fixed for Superset\n\nIt broke.\n\n**Fixed by:** "+by+"\n"); err != nil {
			t.Errorf("a whole row was refused: %v", err)
		}
	}
}

func TestTheTableIsBugsThenGapsInIDOrder(t *testing.T) {
	dir := t.TempDir()
	for id, text := range map[string]string{
		"G-002.md":  "# G-002 · named\n\nNot \\| there.\n\n**Where:** `internal/plan`\n",
		"B-010.md":  "# B-010 · open\n\nTen.\n\n**Fixed by:** nothing yet\n",
		"B-009.md":  "# B-009 · open\n\nNine.\n\n**Fixed by:** nothing yet\n",
		"README.md": "# The register\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, id), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := Table(&b, rows); err != nil {
		t.Fatal(err)
	}
	want := "## Bugs\n\n| id | what it did | state | fixed by |\n| --- | --- | --- | --- |\n" +
		"| B-009 | Nine. | open | nothing yet |\n| B-010 | Ten. | open | nothing yet |\n\n" +
		"## Gaps\n\n| id | what | state | where |\n| --- | --- | --- | --- |\n" +
		"| G-002 | Not \\| there. | named | `internal/plan` |\n"
	if b.String() != want {
		t.Errorf("the table:\n%s\nwant:\n%s", b.String(), want)
	}
}

// The gate: every Go test a row names exists in the tree, so removing a fixed
// row's test reds here (X-200).
func TestEveryTestARowNamesExists(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	if _, err := os.Stat(filepath.Join(root, "internal", "cli")); err != nil {
		t.Skip("the rest of the repo is not in this tree (a docs-only push's copy)")
	}
	rows, err := Read(filepath.Join(root, "docs", "register"))
	if err != nil {
		t.Fatal(err)
	}
	declared, err := Declared(root)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := ParseMissing(missingList)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range CheckTests(rows, declared, listed) {
		t.Error(e)
	}
}

func TestARowNamingAMissingTestIsRefused(t *testing.T) {
	rows := []Row{{ID: "B-901", By: "`TestGone` and `TestHere/sub` ([#1](https://github.com/acme/skein/pull/1))"}}
	declared := map[string]bool{"TestHere": true}
	errs := CheckTests(rows, declared, nil)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "B-901") || !strings.Contains(errs[0].Error(), "TestGone") {
		t.Fatalf("a missing test: %v", errs)
	}
	if errs := CheckTests(rows, declared, map[string]string{"B-901 TestGone": "gone before the register read it"}); len(errs) != 0 {
		t.Errorf("a listed test was refused: %v", errs)
	}
	if errs := CheckTests(rows, map[string]bool{"TestHere": true, "TestGone": true}, map[string]string{"B-901 TestGone": "x"}); len(errs) != 1 {
		t.Errorf("a listed test that exists again: %v", errs)
	}
	if errs := CheckTests(nil, declared, map[string]string{"B-901 TestGone": "x"}); len(errs) != 1 {
		t.Errorf("a listed test no row names: %v", errs)
	}
	if got := NamedTests("`Test` `internal/plan` `go test -run TestA|TestB`"); !slices.Equal(got, []string{"TestA", "TestB"}) {
		t.Errorf("named: %v", got)
	}
}
