package main

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The two lists gate oswords holds the tree to. A product file's row, and one of internal/tooling's,
// is one word of the table with its count and what removes it; a test file's is its count alone, for
// all its words, until its words have reasons too. Both are exact, and both only fall: they are held
// to the lists at the merge base, so a row is no way in.

// An osKey is what a row is for: a file and a word's id, "" for all of a test file's words.
type osKey struct{ file, id string }

// osRow is a row of the first list: "<file> <id> <count> <ticket or -> <what removes it>". A count of 0
// is a place a person found and the scan can't see: it allows nothing, and a file may have several.
type osRow struct {
	key   osKey
	count int
	rest  string // the ticket and the words
}

// osRows reads the first list, # comments and blank lines left out.
func osRows(text []byte) ([]osRow, error) {
	var out []osRow
	err := osLines(text, func(l string) error {
		f := strings.SplitN(l, " ", 5)
		if len(f) < 5 || strings.TrimSpace(f[4]) == "" {
			return fmt.Errorf("is not \"<file> <id> <count> <ticket or -> <what removes it>\"")
		}
		n, err := strconv.Atoi(f[2])
		if err != nil || n < 0 {
			return fmt.Errorf("has no count")
		}
		out = append(out, osRow{osKey{f[0], f[1]}, n, f[3] + " " + f[4]})
		return nil
	})
	return out, err
}

// osCounts reads the second list, "<count> <test file>" a line.
func osCounts(text []byte) ([]osRow, error) {
	var out []osRow
	err := osLines(text, func(l string) error {
		count, file, ok := strings.Cut(l, " ")
		n, err := strconv.Atoi(count)
		if !ok || err != nil || n < 1 || strings.Contains(file, " ") {
			return fmt.Errorf("is not \"<count above 0> <test file>\"")
		}
		out = append(out, osRow{key: osKey{file: file}, count: n})
		return nil
	})
	return out, err
}

// osLines hands each row of text to read, and names the line of an error.
func osLines(text []byte, read func(string) error) error {
	for i, l := range strings.Split(string(text), "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if err := read(l); err != nil {
			return fmt.Errorf("line %d %w: %s", i+1, err, l)
		}
	}
	return nil
}

// An osGate is the table and the two lists, at HEAD or at the merge base.
type osGate struct {
	table  []osWord
	rows   []osRow // the first list's
	unseen []osRow // the first list's rows of 0
	tests  []osRow // the second's
}

// readOSGate reads the three files' text.
func readOSGate(table, list, tests []byte) (osGate, error) {
	var g osGate
	var err error
	if g.table, err = osTable(table); err != nil {
		return g, fmt.Errorf("the table: %w", err)
	}
	if g.rows, err = osRows(list); err != nil {
		return g, fmt.Errorf("the list: %w", err)
	}
	for _, r := range g.rows {
		if r.count == 0 {
			g.unseen = append(g.unseen, r)
		}
	}
	g.rows = slices.DeleteFunc(g.rows, func(r osRow) bool { return r.count == 0 })
	if g.tests, err = osCounts(tests); err != nil {
		return g, fmt.Errorf("the tests' list: %w", err)
	}
	return g, nil
}

// osFound is found's hits by row: a product file's by its word, a test's all together.
func osFound(found map[string][]osHit) map[osKey][]osHit {
	out := map[osKey][]osHit{}
	for file, hits := range found {
		for _, h := range hits {
			k := osKey{file: file}
			if !strings.HasSuffix(file, "_test.go") {
				k.id = h.id
			}
			out[k] = append(out[k], h)
		}
	}
	return out
}

// osTestSetUp is what a test uses in place of a system's words, said under a refused test file.
const osTestSetUp = "\n    in a test: clitest's environment for a run of skein, enginetest for one with an Engine, isolate.Home for a home, " +
	"and testdata for a path or a line that is only read"

// problems is what is wrong with the tree, found, under g's lists: a hit with no row, a count above
// its row or below it, a row given twice and a row nothing needs.
func (g osGate) problems(found map[osKey][]osHit) []string {
	var out []string
	words := map[string]osWord{}
	for _, w := range g.table {
		words[w.id] = w
	}
	rows := map[osKey]int{}
	for _, r := range slices.Concat(g.rows, g.tests) {
		if rows[r.key] > 0 {
			out = append(out, r.key.String()+" has two rows")
		}
		rows[r.key] = r.count
	}
	for _, k := range sortedKeys(found) {
		hits, row := found[k], rows[k]
		if len(hits) > row {
			var b strings.Builder
			fmt.Fprintf(&b, "%s names what a system alone knows %d times, and its row allows %d:", k, len(hits), row)
			for _, h := range hits {
				w := words[h.id]
				fmt.Fprintf(&b, "\n    line %d, %s %q: %s. Use %s", h.line, h.id, clipped(h.text), w.why, w.use)
			}
			if k.id == "" {
				b.WriteString(osTestSetUp)
			}
			out = append(out, b.String())
		}
		if len(hits) < row {
			out = append(out, fmt.Sprintf("%s: its row says %d and the file now holds %d: lower the row, so the list only falls", k, row, len(hits)))
		}
	}
	for _, k := range sortedKeys(rows) {
		if len(found[k]) == 0 {
			out = append(out, k.String()+" has a row and nothing for it to hold: take the row off")
		}
	}
	return out
}

// rises is each row of g that base, the lists at the merge base, does not cover: a new one, or a
// count that grew. found is the tree's hits, and files its Go files. Four things may still bring a
// row:
//
//   - a word that is new to the table, or that looks for more than it did, and then the tests' counts;
//   - a file that moved: a path with no row before takes those of files that are gone from the tree;
//   - a file that was split: it takes what a file of its folder lost, so the two together never rise;
//   - a new test file whose every hit is a word the table lets wait (match id).
func (g osGate) rises(base osGate, found map[osKey][]osHit, files []string) []string {
	was, grew, waits := map[string]osWord{}, map[string]bool{}, map[string]bool{}
	for _, w := range base.table {
		was[w.id] = w
	}
	for _, w := range g.table {
		if b := was[w.id]; b.word != w.word || b.match != w.match || !slices.Equal(b.home, w.home) {
			grew[w.id], grew[""] = true, true
		}
		if w.match == "id" {
			waits[w.word] = true
		}
	}
	tree, now := map[string]bool{}, map[osKey]int{}
	for _, f := range files {
		tree[f] = true
	}
	rows := slices.Concat(g.rows, g.tests)
	for _, r := range rows {
		now[r.key] = r.count
	}
	held, before := map[osKey]int{}, map[string]bool{}
	gone, lost := map[string]int{}, map[osKey]int{} // by word; by folder and word
	for _, r := range slices.Concat(base.rows, base.tests) {
		held[r.key], before[r.key.file] = r.count, true
		if !tree[r.key.file] {
			gone[r.key.id] += r.count
		} else if fell := r.count - now[r.key]; fell > 0 {
			lost[osKey{path.Dir(r.key.file), r.key.id}] += fell
		}
	}
	var out []string
	for _, r := range rows {
		over := r.count - held[r.key]
		if over <= 0 || grew[r.key.id] {
			continue
		}
		if !before[r.key.file] {
			from := osKey{path.Dir(r.key.file), r.key.id}
			taken := min(over, gone[r.key.id])
			gone[r.key.id] -= taken
			split := min(over-taken, lost[from])
			lost[from] -= split
			if over -= taken + split; over == 0 {
				continue
			}
			if r.key.id == "" && !slices.ContainsFunc(found[r.key], func(h osHit) bool { return !waits[h.id] }) {
				continue
			}
		}
		out = append(out, fmt.Sprintf("%s: its row says %d and the list at the merge base %d: the list only falls", r.key, r.count, held[r.key]))
	}
	return out
}

func (k osKey) String() string { return strings.TrimSpace(k.file + " " + k.id) }

// sortedKeys is m's keys by file, then id.
func sortedKeys[V any](m map[osKey]V) []osKey {
	return slices.SortedFunc(maps.Keys(m), func(a, b osKey) int {
		return cmp.Or(strings.Compare(a.file, b.file), strings.Compare(a.id, b.id))
	})
}

// clipped is s in one line of a refusal's.
func clipped(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:60]) + "..."
	}
	return s
}

// osPaths are the Go files the scan reads, from a list a line each: none under a testdata folder.
func osPaths(in io.Reader) ([]string, error) {
	b, err := io.ReadAll(in)
	if err != nil {
		return nil, err
	}
	var out []string
	for p := range strings.Lines(string(b)) {
		if p = strings.TrimSpace(p); strings.HasSuffix(p, ".go") && !strings.Contains("/"+p, "/testdata/") {
			out = append(out, p)
		}
	}
	return out, nil
}

// The files gate oswords reads, below the clone's folder and below the folder that holds them as
// they were at the merge base.
const (
	osTableFile = "gate/os-words.txt"
	osListFile  = "gate/os-list.txt"
	osTestsFile = "gate/os-list-tests.txt"
)

// osGateAt is the table and the lists below dir. A base whose table is missing or empty has none
// yet: has is false.
func osGateAt(dir string) (g osGate, has bool, err error) {
	var text [3][]byte
	for i, name := range []string{osTableFile, osListFile, osTestsFile} {
		if text[i], err = readFile(filepath.Join(dir, filepath.FromSlash(name))); err != nil && !os.IsNotExist(err) {
			return g, false, err
		}
	}
	if len(text[0]) == 0 {
		return g, false, nil
	}
	g, err = readOSGate(text[0], text[1], text[2])
	return g, true, err
}

// oswords is 1 when a Go file of paths, the tree's, names what a system alone knows and its row does
// not allow it, or allows more than it holds, or a row is more than base, the folder that holds the
// lists as they were at the merge base, allows. show prints every hit and judges nothing; write
// writes the counts again, a row that has no words yet as one to be given some.
func oswords(root, base, mode string, paths io.Reader, o, e *lines) int {
	fail := func(err error) int { e.f("oswords: %v\n", err); return 1 }
	g, has, err := osGateAt(root)
	if err == nil && !has {
		err = fmt.Errorf("%s is not there", osTableFile)
	}
	if err != nil {
		return fail(err)
	}
	files, err := osPaths(paths)
	if err != nil {
		return fail(err)
	}
	if len(files) == 0 {
		return fail(fmt.Errorf("no Go file was handed in, so nothing was read"))
	}
	hits, err := osScan(g.table, files, func(p string) ([]byte, error) { return readFile(filepath.Join(root, filepath.FromSlash(p))) })
	if err != nil {
		return fail(err)
	}
	switch mode {
	case "-show":
		for _, f := range slices.Sorted(maps.Keys(hits)) {
			for _, h := range hits[f] {
				o.f("%s:%d\t%s\t%q\n", f, h.line, h.id, h.text)
			}
		}
		return 0
	case "-write":
		return osWrite(root, g, osFound(hits), o, e)
	}
	found := osFound(hits)
	bad := g.problems(found)
	for _, r := range g.unseen {
		if !slices.Contains(files, r.key.file) {
			bad = append(bad, r.key.String()+" has a row of 0 and the file is gone: take the row off")
		}
	}
	was, has, err := osGateAt(base)
	if err != nil {
		return fail(fmt.Errorf("at the merge base: %w", err))
	}
	held := "each held to the merge base"
	if has {
		bad = append(bad, g.rises(was, found, files)...)
	} else {
		held = "the merge base has no list yet, so none is held to it"
	}
	for _, b := range bad {
		o.f("oswords: %s\n", b)
	}
	if len(bad) > 0 {
		o.f("oswords: what a system alone knows belongs to a platform library (arch.ports.24): docs/testing.md, \"What a system alone knows\"\n")
		return 1
	}
	o.f("oswords: %d Go files read; %d rows and %d test files' counts are exact, %s; %d places it can't see are listed\n", len(files), len(g.rows), len(g.tests), held, len(g.unseen))
	return 0
}

// osWrite writes the two lists' counts again from found, each list's # lines as they were, and says
// each row that has no words. The base still holds what it writes: a count that rose is red.
func osWrite(root string, g osGate, found map[osKey][]osHit, o, e *lines) int {
	rest := map[osKey]string{}
	for _, r := range g.rows {
		rest[r.key] = r.rest
	}
	text := map[string]*strings.Builder{osListFile: {}, osTestsFile: {}}
	for name, b := range text {
		old, err := readFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil && !os.IsNotExist(err) {
			e.f("oswords: %v\n", err)
			return 1
		}
		head, _ := listHead(old)
		b.WriteString(head)
	}
	keys := map[osKey][]osHit{}
	maps.Copy(keys, found)
	for _, r := range g.unseen {
		keys[r.key] = found[r.key]
	}
	for _, k := range sortedKeys(keys) {
		for _, r := range g.unseen {
			if r.key == k {
				text[osListFile].WriteString(k.file + " " + k.id + " 0 " + r.rest + "\n")
			}
		}
		if len(found[k]) == 0 {
			continue
		}
		n := strconv.Itoa(len(found[k]))
		if k.id == "" {
			text[osTestsFile].WriteString(n + " " + k.file + "\n")
			continue
		}
		words, ok := rest[k]
		if !ok {
			o.f("oswords: %s is a new row: write what removes it in %s, or take the word out of the file\n", k, osListFile)
			words = "-"
		}
		text[osListFile].WriteString(k.file + " " + k.id + " " + n + " " + words + "\n")
	}
	for name, b := range text {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(b.String()), 0o644); err != nil { //nolint:gosec // a tracked file of the clone's, read by everyone
			e.f("oswords: %v\n", err)
			return 1
		}
	}
	o.f("oswords: the counts of %s and %s are the tree's\n", osListFile, osTestsFile)
	return 0
}
