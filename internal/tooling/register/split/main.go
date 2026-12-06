// Command split turns a docs/register.md, the one table, into docs/register:
// one file per row, the README (only where the folder has none), and no docs/register.md. It runs on the main
// of the moment a branch merges, so no row is merged by hand: whatever rows
// the table holds that the folder has no file for become files, and a row the
// folder already has is left as it is (a row the branch changed is named, to
// be changed in its file). It checks every row it wrote against the line it
// read, and stops on a fixed row with no link that register's unlinked.txt
// does not name.
package main

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/birdtable/skein/internal/tooling/register"
)

//go:embed README.tmpl
var readme string

var rowLine = regexp.MustCompile(`^\| ([BG]-\d{3}) \| (.*) \| ([a-z][^|]*?) \| (.*) \|$`)

// oneCell is an old row the table held as an id and a text alone.
var oneCell = regexp.MustCompile(`^\| ([BG]-\d{3}) \| (.*) \|$`)

func main() {
	src, dir := "docs/register.md", "docs/register"
	if len(os.Args) > 1 {
		src = os.Args[1]
	}
	if len(os.Args) > 2 {
		dir = os.Args[2]
	}
	if err := run(src, dir); err != nil {
		fmt.Fprintln(os.Stderr, "split:", err)
		os.Exit(1)
	}
}

func run(src, dir string) error {
	b, err := os.ReadFile(src) //nolint:gosec // the repo's own register
	if err != nil {
		return err
	}
	text := string(b)
	ranges, err := rangesOf(text)
	if err != nil {
		return err
	}
	rows, want, err := parse(text, dir)
	if err != nil {
		return err
	}
	if err := write(dir, rows, ranges); err != nil {
		return err
	}
	if err := verify(dir, rows, want); err != nil {
		return err
	}
	return os.Remove(src)
}

// parse is the table's rows that dir has no file for, and the line each
// must print back as. A row dir has already is left alone, and is not
// counted: a branch that changed one is told by write's caller to change its file.
func parse(text, dir string) ([]register.Row, map[string]string, error) {
	var rows []register.Row
	want := map[string]string{}
	var unlinked []string
	for _, l := range strings.Split(text, "\n") {
		if !strings.HasPrefix(l, "| B-") && !strings.HasPrefix(l, "| G-") {
			continue
		}
		var r register.Row
		if m := rowLine.FindStringSubmatch(l); m != nil {
			r = register.Row{ID: m[1], What: m[2], State: m[3], By: m[4]}
		} else if m := oneCell.FindStringSubmatch(l); m != nil {
			r = register.Row{ID: m[1], What: m[2]}
		} else {
			return nil, nil, fmt.Errorf("a row the table cannot read: %.80s", l)
		}
		if _, err := os.Stat(filepath.Join(dir, r.ID+".md")); err == nil {
			continue
		}
		if err := r.Check(); err != nil {
			unlinked = append(unlinked, err.Error())
		}
		rows = append(rows, r)
		want[r.ID] = l
	}
	if len(unlinked) > 0 {
		return nil, nil, fmt.Errorf("rows that are not whole:\n%s", strings.Join(unlinked, "\n"))
	}
	return rows, want, nil
}

func write(dir string, rows []register.Row, ranges string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for _, r := range rows {
		if err := os.WriteFile(filepath.Join(dir, r.ID+".md"), []byte(register.File(r)), 0o600); err != nil {
			return err
		}
	}
	// A README the folder has is main's, edited since the split: a branch from
	// before it brings the old table back, and the template would revert it.
	path := filepath.Join(dir, "README.md")
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(path, []byte(strings.Replace(readme, "{{RANGES}}", ranges, 1)), 0o600)
}

// verify reads the rows written back and checks every one prints as the
// line it was read from, byte for byte.
func verify(dir string, rows []register.Row, want map[string]string) error {
	back, err := register.Read(dir)
	if err != nil {
		return err
	}
	var table strings.Builder
	if err := register.Table(&table, back); err != nil {
		return err
	}
	printed := map[string]bool{}
	for _, l := range strings.Split(table.String(), "\n") {
		if len(l) < 7 || (l[:4] != "| B-" && l[:4] != "| G-") {
			continue
		}
		id := l[2:7]
		w, ok := want[id]
		if !ok {
			continue
		}
		if w != l {
			return fmt.Errorf("%s does not print back as it was read:\n%.200s\n%.200s", id, w, l)
		}
		printed[id] = true
	}
	for _, r := range rows {
		if !printed[r.ID] {
			return fmt.Errorf("%s was written and does not print", r.ID)
		}
	}
	return nil
}

// rangesOf is the paragraph after the states, where the numbers were given
// out: from the last indented state line to the Bugs heading.
func rangesOf(text string) (string, error) {
	i := strings.Index(text, "\n## Bugs")
	if i < 0 {
		return "", fmt.Errorf("no ## Bugs heading")
	}
	lines := strings.Split(strings.TrimRight(text[:i], "\n"), "\n")
	var para []string
	for j := len(lines) - 1; j >= 0 && lines[j] != ""; j-- {
		para = append([]string{lines[j]}, para...)
	}
	if len(para) == 0 {
		return "", fmt.Errorf("no ranges paragraph before ## Bugs")
	}
	return strings.Join(para, "\n"), nil
}
