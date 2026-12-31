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
// is one word of the table with its count and what removes it; a test file's is one count for all its
// words, and why they stay. Both are exact, and both only fall: they are held to the lists at the
// merge base, so a row is no way in.

// An osKey is what a row is for: a file and a word's id, "" for all of a test file's words.
type osKey struct{ file, id string }

// osRow is a row of the first list, "<file> <id> <count> <ticket or -> <what removes it>", or of the
// second (osCounts). A count of 0 is a place a person found and the scan can't see: it allows nothing,
// and a file may have several.
type osRow struct {
	key   osKey
	count int
	rest  string // the ticket and the words, or a test file's reason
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

// osCounts reads the second list, "<count> <test file> <why its words stay>" a line. A row with no
// reason is refused, but for the merge base's (base), whose rows may be from before they had one.
func osCounts(text []byte, base bool) ([]osRow, error) {
	var out []osRow
	err := osLines(text, func(l string) error {
		count, rest, _ := strings.Cut(l, " ")
		file, why, _ := strings.Cut(rest, " ")
		n, err := strconv.Atoi(count)
		if err != nil || n < 1 || file == "" {
			return fmt.Errorf("is not \"<count above 0> <test file> <why its words stay>\"")
		}
		if !base && (why == "" || why == noReason) {
			return fmt.Errorf("gives no reason: write why its words stay after the file, or take them out of it")
		}
		out = append(out, osRow{osKey{file: file}, n, why})
		return nil
	})
	return out, err
}

// noReason is what oswords -write puts where a person owes a row its words. The reader refuses it.
const noReason = "-"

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

// An osGate is the table, the two lists and the exemptions' rows, at HEAD or at the merge base.
type osGate struct {
	table  []osWord
	rows   []osRow  // the first list's
	unseen []osRow  // the first list's rows of 0
	tests  []osRow  // the second's
	exempt []string // the paths gate/exemptions.yaml's rows name
}

// readOSGate reads the three files' text, at the merge base or at HEAD (osTable).
func readOSGate(table, list, tests []byte, base bool) (osGate, error) {
	var g osGate
	var err error
	if g.table, err = osTable(table, base); err != nil {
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
	if g.tests, err = osCounts(tests, base); err != nil {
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

// rises is each row of g the lists at the merge base, base, do not cover: a new one, or a count that
// grew. counted is the tree's hits by base's own table, so a word new to the table brings its rows
// and frees no other count; a file git reads as added is read by today's, found. Three things may
// still bring a row:
//
//   - a file that moved takes the rows it had, never more;
//   - an added file split off another takes what that one file lost of each word, in its folder or
//     below it. A test file's words are not told apart, so an added one takes none;
//   - an added test file whose every hit is a word the table lets wait (match id).
func (g osGate) rises(base osGate, found, counted map[osKey][]osHit, git osChanges) []string {
	waits := map[string]bool{}
	for _, w := range g.table {
		if w.match == "id" {
			waits[w.word] = true
		}
	}
	over, lost := g.over(base, found, counted, git)
	var out []string
	for _, f := range slices.Sorted(maps.Keys(over)) {
		if git.added[f] {
			test := found[osKey{file: f}]
			waiting := len(test) > 0 && !slices.ContainsFunc(test, func(h osHit) bool { return !waits[h.id] })
			if waiting || splitOff(f, over[f], lost) {
				continue
			}
		}
		for _, k := range sortedKeys(over[f]) {
			out = append(out, fmt.Sprintf("%s: %d more than the list at the merge base allows: the list only falls", k, over[f][k]))
		}
	}
	return out
}

// over is, by file, what each row of g is above what the base's lists allow it, and what each row of
// a product file that stands has lost since.
func (g osGate) over(base osGate, found, counted map[osKey][]osHit, git osChanges) (over map[string]map[osKey]int, lost map[osKey]int) {
	held := map[osKey]int{}
	lost = map[osKey]int{}
	for _, r := range base.tests {
		held[r.key] = r.count
	}
	for _, r := range base.rows {
		held[r.key], lost[r.key] = r.count, r.count-len(counted[r.key])
	}
	for _, from := range git.moved { // its rows are the new path's
		maps.DeleteFunc(lost, func(k osKey, _ int) bool { return k.file == from })
	}
	over = map[string]map[osKey]int{}
	for _, r := range slices.Concat(g.rows, g.tests) {
		n, was := len(counted[r.key]), held[r.key]
		if git.added[r.key.file] {
			n = len(found[r.key])
		} else if from := git.moved[r.key.file]; from != "" {
			was = held[osKey{from, r.key.id}]
		}
		if n > was {
			if over[r.key.file] == nil {
				over[r.key.file] = map[osKey]int{}
			}
			over[r.key.file][r.key] = n - was
		}
	}
	return over, lost
}

// splitOff is whether one file of f's folder, or of one above it, lost all that f's rows are over,
// each word its own, and takes it off what that file lost.
func splitOff(f string, over, lost map[osKey]int) bool {
	from := map[string]bool{}
	for k, n := range lost {
		if n > 0 && strings.HasPrefix(path.Dir(f)+"/", path.Dir(k.file)+"/") {
			from[k.file] = true
		}
	}
	for _, src := range slices.Sorted(maps.Keys(from)) {
		all := true
		for k, n := range over {
			all = all && lost[osKey{src, k.id}] >= n
		}
		if all {
			for k, n := range over {
				lost[osKey{src, k.id}] -= n
			}
			return true
		}
	}
	return false
}

// osChanges is what git says of the tree's files since the merge base: the added ones, and each
// that moved, its path before by its path now.
type osChanges struct {
	added map[string]bool
	moved map[string]string
}

// osChanged reads git's name-status lines of the added and the moved, "A TAB <path>" and "R<how
// alike> TAB <path before> TAB <path now>". A base with lists and no such file is an error, since a
// new file would then read as an old one.
func osChanged(file string) (osChanges, error) {
	c := osChanges{map[string]bool{}, map[string]string{}}
	b, err := readFile(file)
	if err != nil {
		return c, err
	}
	for l := range strings.Lines(string(b)) {
		switch f := strings.Split(strings.TrimRight(l, "\r\n"), "\t"); {
		case len(f) == 2 && f[0] == "A":
			c.added[f[1]] = true
		case len(f) == 3 && strings.HasPrefix(f[0], "R"):
			c.moved[f[2]] = f[1]
		default:
			return c, fmt.Errorf("%s: %q is no added or moved file", file, l)
		}
	}
	return c, nil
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

// osPaths are the files the scan reads, Go's and the recipes, from a list a line each: none under a
// testdata folder.
func osPaths(in io.Reader) ([]string, error) {
	b, err := io.ReadAll(in)
	if err != nil {
		return nil, err
	}
	var out []string
	for p := range strings.Lines(string(b)) {
		if p = strings.TrimSpace(p); (strings.HasSuffix(p, ".go") || recipeFile(p)) && !strings.Contains("/"+p, "/testdata/") {
			out = append(out, p)
		}
	}
	return out, nil
}

// The files gate oswords reads, below the clone's folder. The folder the member writes them to as
// they were at the merge base holds each beside the others (osBase).
const (
	osTableFile   = "gate/os-words.txt"
	osListFile    = "gate/os-list.txt"
	osTestsFile   = "gate/os-list-tests.txt"
	osChangesFile = "gate/os-changes.txt" // git's, in the base's folder alone
)

// osWriteMode is the argument that has the lists written and not judged.
const osWriteMode = "-write"

// osBase is where the merge base's folder dir holds the file named name.
func osBase(dir, name string) string { return filepath.Join(dir, "base-"+path.Base(name)) }

// osGateAt is the table and the lists below dir, the clone's folder or the base's. A base whose table is missing or empty has none
// yet: has is false.
func osGateAt(dir string, base bool) (g osGate, has bool, err error) {
	var text [4][]byte
	for i, name := range []string{osTableFile, osListFile, osTestsFile, osExemptFile} {
		at := filepath.Join(dir, filepath.FromSlash(name))
		if base {
			at = osBase(dir, name)
		}
		if text[i], err = readFile(at); err != nil && !os.IsNotExist(err) {
			return g, false, err
		}
	}
	if len(text[0]) == 0 {
		return g, false, nil
	}
	g, err = readOSGate(text[0], text[1], text[2], base)
	g.exempt = exemptedPaths(text[3])
	return g, true, err
}

// oswords is 1 when a Go file of paths, the tree's, names what a system alone knows and its row does
// not allow it, or allows more than it holds, or carries a system's own code with no row in
// gate/exemptions.yaml (exemptProblems), or a row is more than base, the folder that holds the
// lists as they were at the merge base, allows. show prints every hit and judges nothing; write
// writes the counts again, a row that has no words yet as one to be given some.
func oswords(root, base, mode string, paths io.Reader, o, e *lines) int {
	fail := func(err error) int { e.f("oswords: %v\n", err); return 1 }
	g, has, err := osGateAt(root, false)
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
		return fail(fmt.Errorf("no file was handed in, so nothing was read"))
	}
	read := func(p string) ([]byte, error) { return readFile(filepath.Join(root, filepath.FromSlash(p))) }
	hits, err := osScan(g.table, files, read)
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
	case osWriteMode:
		return osWrite(root, g, osFound(hits), o, e)
	}
	found := osFound(hits)
	bad := append(g.problems(found), exemptProblems(hits, g.exempt)...)
	for _, r := range g.unseen {
		if !slices.Contains(files, r.key.file) {
			bad = append(bad, r.key.String()+" has a row of 0 and the file is gone: take the row off")
		}
	}
	rose, held, err := g.heldTo(base, found, files, read)
	if err != nil {
		return fail(err)
	}
	bad = append(bad, rose...)
	for _, b := range bad {
		o.f("oswords: %s\n", b)
	}
	if len(bad) > 0 {
		o.f("oswords: what a system alone knows belongs to a platform library (arch.ports.24): docs/testing.md, \"What a system alone knows\"\n")
		return 1
	}
	o.f("oswords: %d Go files read; %d rows, %d test files' counts and %d exempted files are exact, %s; %d places it can't see are listed\n",
		len(files), len(g.rows), len(g.tests), len(g.exempt), held, len(g.unseen))
	return 0
}

// heldTo is what of g, found in files, the lists in the merge base's folder dir do not allow, and in
// words what they were held to.
func (g osGate) heldTo(dir string, found map[osKey][]osHit, files []string, read func(string) ([]byte, error)) (bad []string, words string, err error) {
	was, has, err := osGateAt(dir, true)
	if err != nil {
		return nil, "", fmt.Errorf("at the merge base: %w", err)
	}
	if !has {
		return nil, "the merge base has no list yet, so none is held to it", nil
	}
	changes, err := osChanged(osBase(dir, osChangesFile))
	if err != nil {
		return nil, "", err
	}
	counted := found
	if !slices.EqualFunc(was.table, g.table, sameWord) {
		old, err := osScan(was.table, files, read)
		if err != nil {
			return nil, "", err
		}
		counted = osFound(old)
	}
	return append(g.rises(was, found, counted, changes), exemptRises(g.exempt, was.exempt, changes)...), "each held to the merge base", nil
}

// osWrite writes the two lists' counts again from found, each list's # lines as they were, and says
// each row that has no words. The base still holds what it writes: a count that rose is red.
func osWrite(root string, g osGate, found map[osKey][]osHit, o, e *lines) int {
	rest := map[osKey]string{}
	for _, r := range slices.Concat(g.rows, g.tests) {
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
	keys, unseen := map[osKey][]osHit{}, map[osKey]string{}
	maps.Copy(keys, found)
	for _, r := range g.unseen {
		keys[r.key] = found[r.key]
		unseen[r.key] += r.key.file + " " + r.key.id + " 0 " + r.rest + "\n"
	}
	for _, k := range sortedKeys(keys) {
		b := text[osListFile]
		b.WriteString(unseen[k])
		if len(found[k]) == 0 {
			continue
		}
		n := strconv.Itoa(len(found[k]))
		words, ok := rest[k]
		name, row := osListFile, k.file+" "+k.id+" "+n
		ask := "write what removes it in %s, or take the word out of the file"
		if k.id == "" {
			name, row = osTestsFile, n+" "+k.file
			ask = "write why its words stay in %s, or take them out of the file"
		}
		if !ok {
			words = noReason
			o.f("oswords: %s is a new row: "+ask+"\n", k, name)
		}
		b = text[name]
		b.WriteString(row + " " + words + "\n")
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
