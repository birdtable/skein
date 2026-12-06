package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// bareTempDir is a temp folder made in its unresolved spelling: t.TempDir()
// (any receiver), os.TempDir() and os.MkdirTemp("", ...), each of which reads
// TMPDIR as it is set, so on a Mac it can sit under a link (/tmp is
// /private/tmp, /var is /private/var).
func bareTempDir() *regexp.Regexp { return regexp.MustCompile(`\.TempDir\(\)|os\.MkdirTemp\(""`) }

// bareCalls counts a test file's bare temp folder calls, leaving out lines
// that are comments.
func bareCalls(text []byte) int {
	n := 0
	s := bufio.NewScanner(bytes.NewReader(text))
	s.Buffer(make([]byte, 0, 64*1024), 1<<24)
	re := bareTempDir()
	for s.Scan() {
		if l := strings.TrimSpace(s.Text()); !strings.HasPrefix(l, "//") {
			n += len(re.FindAllStringIndex(l, -1))
		}
	}
	return n
}

// tempdirRows reads the baseline: "<count> <path> [word]" a line, # comments
// and blank lines left out.
func tempdirRows(text []byte) (map[string]int, error) {
	rows := map[string]int{}
	for i, l := range strings.Split(string(text), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Fields(l)
		n, err := strconv.Atoi(f[0])
		if len(f) < 2 || len(f) > 3 || err != nil || n < 1 {
			return nil, &rowError{line: i + 1, text: l}
		}
		rows[f[1]] = n
	}
	return rows, nil
}

type rowError struct {
	line int
	text string
}

func (r *rowError) Error() string {
	return "line " + strconv.Itoa(r.line) + " is not \"<count> <path> [word]\" with a count above 0: " + r.text
}

// tempdirs is 1 when a test file holds more bare temp folder calls than its
// row in the baseline allows, or fewer, or a row names a file that is gone
// (Refs #896). It reads every file the baseline names and every
// changed _test.go among paths, which the Taskfile hands it, under root; a file with no
// row is allowed none, so a new test file never edits the baseline, and a row
// that could be lower is red too, so the baseline only falls. It runs no git.
func tempdirs(root, baseline string, paths []string, o, e *lines) int {
	b, err := readFile(filepath.Join(root, baseline))
	if err != nil {
		e.f("tempdirs: %v\n", err)
		return 1
	}
	rows, err := tempdirRows(b)
	if err != nil {
		e.f("tempdirs: %s: %v\n", baseline, err)
		return 1
	}
	seen := map[string]bool{}
	var files []string
	for p := range rows {
		files = append(files, p)
	}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") && !strings.Contains(p, "/testdata/") {
			files = append(files, p)
		}
	}
	red := 0
	for _, p := range files {
		if seen[p] {
			continue
		}
		seen[p] = true
		text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p))) //nolint:gosec // a test file of the clone's, named by the baseline or the change
		row := rows[p]
		switch {
		case os.IsNotExist(err) && row > 0:
			o.f("tempdirs: %s has a row in %s and is gone: remove its row\n", p, baseline)
			red++
		case os.IsNotExist(err):
		case err != nil:
			e.f("tempdirs: %v\n", err)
			return 1
		default:
			switch n := bareCalls(text); {
			case n > row:
				o.f("tempdirs: %s makes %d temp folders with t.TempDir(), os.TempDir() or os.MkdirTemp(\"\", ...), and its row allows %d: "+
					"use isolate.TempDir(t), the folder with its links followed, so a path the code resolves reads as the test wrote it under a linked TMPDIR\n", p, n, row)
				red++
			case n < row:
				o.f("tempdirs: %s makes %d bare temp folders and its row in %s says %d: lower its row to %d (or remove it at 0), so the baseline only falls\n", p, n, baseline, row, n)
				red++
			}
		}
	}
	if red > 0 {
		return 1
	}
	o.f("tempdirs: %d test files read, each within its row in %s\n", len(seen), baseline)
	return 0
}

// listHead is a list's leading # lines, and the word each row carries after
// its path.
func listHead(text []byte) (string, map[string]string) {
	var header strings.Builder
	words := map[string]string{}
	head := true
	for l := range strings.SplitSeq(string(text), "\n") {
		if head && strings.HasPrefix(l, "#") {
			header.WriteString(l + "\n")
			continue
		}
		head = false
		if f := strings.Fields(l); len(f) == 3 {
			words[f[1]] = f[2]
		}
	}
	return header.String(), words
}

// tempdirsWrite writes the baseline again from paths, the tree's test files
// (git ls-files '*_test.go', which the caller runs): its # header as it was,
// then a row for each file the check reads that holds a bare call, a file at
// 0 dropped. A row keeps the word it had after its path; a file new to the
// list takes "link" when it makes a link of its own (os.Symlink). It is the
// count the member makes (bareCalls), so a recount never disagrees with the
// check, and only this raises a row: the check reds a low one and writes
// nothing.
func tempdirsWrite(root, baseline string, paths []string, o, e *lines) int {
	old, err := readFile(filepath.Join(root, baseline))
	if err != nil && !os.IsNotExist(err) {
		e.f("tempdirs: %v\n", err)
		return 1
	}
	var b strings.Builder
	header, words := listHead(old)
	b.WriteString(header)
	slices.Sort(paths)
	rows, calls := 0, 0
	for _, p := range slices.Compact(paths) {
		if !strings.HasSuffix(p, "_test.go") || strings.Contains(p, "/testdata/") {
			continue
		}
		text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p))) //nolint:gosec // a test file of the clone's, named by the caller
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			e.f("tempdirs: %v\n", err)
			return 1
		}
		n := bareCalls(text)
		if n == 0 {
			continue
		}
		b.WriteString(strconv.Itoa(n) + " " + p)
		if w, kept := words[p]; kept {
			b.WriteString(" " + w)
		} else if bytes.Contains(text, []byte("Symlink(")) {
			b.WriteString(" link")
		}
		b.WriteString("\n")
		rows, calls = rows+1, calls+n
	}
	if err := os.WriteFile(filepath.Join(root, baseline), []byte(b.String()), 0o644); err != nil { //nolint:gosec // a tracked file of the clone's, read by everyone
		e.f("tempdirs: %v\n", err)
		return 1
	}
	o.f("tempdirs: %s holds %d bare calls in %d files\n", baseline, calls, rows)
	return 0
}
