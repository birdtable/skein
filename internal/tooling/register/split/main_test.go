package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/register"
)

const table = `# The register

## States

    fixed     fixed in the tree

B-001 to B-005 came with the scaffold,
and G-001 with the first gap.

## Bugs

| id | what it did | state | fixed by |
| --- | --- | --- | --- |
| B-001 | It broke. | fixed | ` + "`TestIt`" + ` ([#6](https://github.com/acme/skein/pull/6)) |
| B-002 | It broke again. | fixed | ` + "`TestAgain`" + ` |

## Gaps

| id | what | state | where |
| --- | --- | --- | --- |
| G-001 | Not there. | named | the roster |
`

// The table becomes a file per row that prints back as the table, byte for
// byte, and the table is removed. A fixed row with no link stops the split
// and is named, and a row the folder already has is left alone: what makes a
// re-run on a later main safe.
//
// What it costs when this fails: a row changes on its way into the folder,
// or a branch's rebase loses the rows it added.
func TestTheTableBecomesOneFilePerRow(t *testing.T) {
	dir := t.TempDir()
	src, out := filepath.Join(dir, "register.md"), filepath.Join(dir, "register")
	if err := os.WriteFile(src, []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run(src, out)
	if err == nil || !strings.Contains(err.Error(), "B-002") || strings.Contains(err.Error(), "B-001") {
		t.Fatalf("a fixed row with no link: %v", err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatal("a stopped split removed the table")
	}
	linked := strings.Replace(table, "| fixed | `TestAgain` |", "| fixed | `TestAgain` ([#7](https://github.com/acme/skein/pull/7)) |", 1)
	if err := os.WriteFile(src, []byte(linked), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(src, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err == nil {
		t.Error("the table is still there")
	}
	rows, err := register.Read(out)
	if err != nil || len(rows) != 3 || rows[1].ID != "B-002" || !strings.Contains(rows[1].By, "pull/7") {
		t.Fatalf("rows %v, err %v", rows, err)
	}
	b, _ := os.ReadFile(filepath.Join(out, "README.md"))
	if !strings.Contains(string(b), "B-001 to B-005 came with the scaffold,\nand G-001 with the first gap.") {
		t.Errorf("the README lost the ranges paragraph:\n%s", b)
	}

	// a later main: a branch's table, with B-001 as it was and a row B-003 the folder lacks
	later := strings.Replace(linked, "| B-001 | It broke. |", "| B-001 | It broke, edited here. |", 1) + "| B-003 | A new one. | open | nothing yet |\n"
	if err := os.WriteFile(src, []byte(later), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(src, out); err != nil {
		t.Fatal(err)
	}
	rows, err = register.Read(out)
	if err != nil || len(rows) != 4 || rows[0].What != "It broke." {
		t.Fatalf("a row already in the folder was overwritten, or B-003 lost: %v %v", rows, err)
	}
}

// A README the folder already has, edited since the split, survives a split
// of an old table byte for byte, while the rows still become files.
//
// What it costs when this fails: every old branch rebased onto main reverts
// main's README to the template, and nobody sees it.
func TestAnEditedREADMEIsLeftByteForByte(t *testing.T) {
	dir := t.TempDir()
	src, out := filepath.Join(dir, "register.md"), filepath.Join(dir, "register")
	linked := strings.Replace(table, "| fixed | `TestAgain` |", "| fixed | `TestAgain` ([#7](https://github.com/acme/skein/pull/7)) |", 1)
	if err := os.WriteFile(src, []byte(linked), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		t.Fatal(err)
	}
	edited := []byte("# The register, edited since the split\n\nnot the template\n")
	if err := os.WriteFile(filepath.Join(out, "README.md"), edited, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(src, out); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "README.md")); string(b) != string(edited) {
		t.Errorf("the README was rewritten:\n%s", b)
	}
	if rows, err := register.Read(out); err != nil || len(rows) != 3 {
		t.Errorf("the rows were not written: %v %v", rows, err)
	}
}

// An old row the table held as one cell reads back as the same line, and a
// new row cannot be written in that shape.
func TestAnOldOneCellRowPrintsBackAsItWas(t *testing.T) {
	line := "| G-459 | It was old, and said so. ([#186](https://github.com/acme/skein/pull/186)) |"
	rows, want, err := parse(line+"\n", t.TempDir())
	if err != nil || len(rows) != 1 || !rows[0].Legacy() {
		t.Fatalf("%v %v", rows, err)
	}
	var b strings.Builder
	if err := register.Table(&b, rows); err != nil || !strings.Contains(b.String(), line+"\n") || want["G-459"] != line {
		t.Errorf("%v\n%s", err, b.String())
	}
	if _, _, err := parse("| G-999 | A new row with no state of its own. |\n", t.TempDir()); err == nil {
		t.Error("a new one-cell row was taken")
	}
}
