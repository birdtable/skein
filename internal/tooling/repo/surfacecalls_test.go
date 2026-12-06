package repo

// 7.7 rules 4 and 7: the surface (internal/cli/cmd) reaches what is below
// the application through the application, and shrinks as the moves land.
// Two counts hold it, both only able to go down: each use the surface makes
// of a name from an L1, L2 or L3 package, by layersTest's placeOf, listed
// in testdata/surface-calls-baseline/<file>.txt, and the surface's lines of
// code under the budgets of testdata/surface-lines/<file>.txt: one file to a
// source file each, so a change to one source file edits only its own
//. SKEIN_GOLDEN=write writes the baseline again
// from the code.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// surfaceDir is the surface the counts read, from this package.
var surfaceDir = filepath.Join("..", "..", "cli", "cmd")

const (
	surfaceModule    = "github.com/birdtable/skein/"
	surfaceBaseline  = "testdata/surface-calls-baseline"
	surfaceBudgetDir = "testdata/surface-lines"
)

// A surfaceUse is one use of a lower package's name: the line the baseline
// keeps, and where it is.
type surfaceUse struct {
	line string // "open.go ledger.Path"
	at   string // "open.go:42"
}

// surfaceUses is every use the Go files under dir (not their tests) make
// of a name from a package below the application, in file and line order.
func surfaceUses(t *testing.T, dir string) []surfaceUse {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []surfaceUse
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, f, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		below := map[string]bool{} // the file's names for packages below the application
		for _, im := range af.Imports {
			p, _ := strconv.Unquote(im.Path.Value) //nolint:errcheck // the parser read it as a string
			rel, ok := strings.CutPrefix(p, surfaceModule)
			if !ok {
				continue
			}
			if pl, known, _ := placeOf(rel, legacy); !known || pl.layer < adapters || pl.layer > domain {
				continue
			}
			name := filepath.Base(p)
			if im.Name != nil {
				name = im.Name.Name
			}
			below[name] = true
		}
		base := filepath.Base(f)
		ast.Inspect(af, func(n ast.Node) bool {
			s, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := s.X.(*ast.Ident); ok && below[id.Name] {
				out = append(out, surfaceUse{line: base + " " + id.Name + "." + s.Sel.Name, at: fmt.Sprintf("%s:%d", base, fset.Position(s.Pos()).Line)})
			}
			return true
		})
	}
	return out
}

// surfaceShard is the baseline file that holds file's lines.
func surfaceShard(file string) string { return surfaceBaseline + "/" + file + ".txt" }

// surfaceFaults is each use beyond what its own file's baseline holds,
// named where it is, and each line of a baseline no use makes any more.
// baseline is each source file's lines, by the name of the file that
// holds them.
func surfaceFaults(uses []surfaceUse, baseline map[string][]string) []string {
	left := map[string]map[string]int{}
	for file, lines := range baseline {
		left[file] = map[string]int{}
		for _, l := range lines {
			left[file][l]++
		}
	}
	var out []string
	for _, u := range uses {
		file := strings.Fields(u.line)[0]
		if left[file][u.line] > 0 {
			left[file][u.line]--
			continue
		}
		out = append(out, fmt.Sprintf("%s uses %s, which %s does not hold: reach it through the application, since the surface's uses only go down (7.7 rule 7)", u.at, strings.Fields(u.line)[1], surfaceShard(file)))
	}
	for file, lines := range left {
		for l, n := range lines {
			for range n {
				out = append(out, fmt.Sprintf("%s holds %q once more than the code uses it: delete the line (SKEIN_GOLDEN=write writes it), the baseline only goes down", surfaceShard(file), l))
			}
		}
	}
	slices.Sort(out)
	return out
}

// readSurfaceCalls is each source file's baseline lines, from dir/<file>.txt,
// and what is wrong with the folder: a file that is not <file>.go.txt, or a
// line that is not "<file> <pkg>.<Name>" of the file it sits in.
func readSurfaceCalls(t *testing.T, dir string) (map[string][]string, []string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	var faults []string
	for _, e := range ents {
		path := dir + "/" + e.Name()
		file, ok := strings.CutSuffix(e.Name(), ".txt")
		if e.IsDir() || !ok || !strings.HasSuffix(file, ".go") {
			faults = append(faults, fmt.Sprintf("%s is no baseline: one <file>.go.txt per file of internal/cli/cmd", path))
			continue
		}
		for _, l := range readLines(t, path) {
			if f := strings.Fields(l); len(f) != 2 || f[0] != file {
				faults = append(faults, fmt.Sprintf("%s holds %q, which is no use of %s: each line sits in its own file's baseline", path, l, file))
				continue
			}
			out[file] = append(out[file], l)
		}
	}
	return out, faults
}

// writeSurfaceCalls writes uses as the baseline in dir, a file per source
// file that uses a lower name, and deletes the files no source file needs.
func writeSurfaceCalls(t *testing.T, dir string, uses []surfaceUse) {
	t.Helper()
	byFile := map[string][]string{}
	for _, u := range uses {
		file := strings.Fields(u.line)[0]
		byFile[file] = append(byFile[file], u.line)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if _, ok := byFile[strings.TrimSuffix(e.Name(), ".txt")]; !ok {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	for file, lines := range byFile {
		slices.Sort(lines)
		if err := os.WriteFile(filepath.Join(dir, file+".txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// readLines is path's lines, without blank lines and # comments.
func readLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // the test's own testdata
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// What it costs when this fails: the surface grows another call into a
// domain, a store or an adapter, and the surface is judged by a grep.
func TestSurfaceCalls(t *testing.T) {
	uses := surfaceUses(t, surfaceDir)
	if len(uses) == 0 {
		t.Fatal("the surface uses no package below the application, so this read nothing")
	}
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		writeSurfaceCalls(t, surfaceBaseline, uses)
		return
	}
	baseline, faults := readSurfaceCalls(t, surfaceBaseline)
	for _, f := range slices.Concat(faults, surfaceFaults(uses, baseline)) {
		t.Error(f)
	}
}

// The ratchet against planted uses: one new, one the baseline holds, one
// whose line sits in another file's baseline, and a baseline line no use
// makes. Then the folder's own faults: a line in another file's baseline,
// and a file that is no baseline.
func TestSurfaceFaultsFindANewUseAndAStaleLine(t *testing.T) {
	uses := []surfaceUse{{"open.go ledger.Path", "open.go:12"}, {"status.go state.Derive", "status.go:40"}, {"access.go config.Load", "access.go:9"}}
	got := surfaceFaults(uses, map[string][]string{"status.go": {"status.go state.Derive"}, "up.go": {"up.go config.Load"}, "adopt.go": {"access.go config.Load"}})
	want := []string{
		"access.go:9 uses config.Load, which testdata/surface-calls-baseline/access.go.txt does not hold: reach it through the application, since the surface's uses only go down (7.7 rule 7)",
		"open.go:12 uses ledger.Path, which testdata/surface-calls-baseline/open.go.txt does not hold: reach it through the application, since the surface's uses only go down (7.7 rule 7)",
		`testdata/surface-calls-baseline/adopt.go.txt holds "access.go config.Load" once more than the code uses it: delete the line (SKEIN_GOLDEN=write writes it), the baseline only goes down`,
		`testdata/surface-calls-baseline/up.go.txt holds "up.go config.Load" once more than the code uses it: delete the line (SKEIN_GOLDEN=write writes it), the baseline only goes down`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	dir := t.TempDir()
	for name, body := range map[string]string{"adopt.go.txt": "adopt.go config.Load\naccess.go config.Load\n", "notes.md": "x\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lines, faults := readSurfaceCalls(t, dir)
	if !slices.Equal(lines["adopt.go"], []string{"adopt.go config.Load"}) || len(faults) != 2 ||
		!strings.Contains(faults[0], `adopt.go.txt holds "access.go config.Load", which is no use of adopt.go`) ||
		!strings.Contains(faults[1], "notes.md is no baseline") {
		t.Errorf("read %v, with faults:\n%s", lines, strings.Join(faults, "\n"))
	}
}

// What it costs when this fails: the surface grows back by helpers that
// belong below it, and the line budget is a number nobody holds.
func TestSurfaceLines(t *testing.T) {
	budget, faults := readSurfaceBudget(t, surfaceBudgetDir)
	for _, f := range faults {
		t.Error(f)
	}
	files, err := filepath.Glob(filepath.Join(surfaceDir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	sum, seen := 0, map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) //nolint:gosec // the module's own source
		if err != nil {
			t.Fatal(err)
		}
		lines, err := codeLines(f, b)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(f)
		seen[name] = true
		sum += lines
		allowed, ok := budget[name]
		switch {
		case !ok:
			t.Errorf("%s is %d lines of code, and %s/%s.txt holds no budget for it: add the file, with its lines", name, lines, surfaceBudgetDir, name)
		case lines > allowed:
			t.Errorf("%s is %d lines of code, past its budget of %d (%s/%s.txt): move what is not the surface's below it", name, lines, allowed, surfaceBudgetDir, name)
		case lines < allowed:
			t.Errorf("%s is %d lines of code now, and %s/%s.txt holds %d: lower it to %d, the budget only shrinks", name, lines, surfaceBudgetDir, name, allowed, lines)
		}
	}
	for name := range budget {
		if !seen[name] {
			t.Errorf("%s/%s.txt holds a budget for %s, which is no file of internal/cli/cmd now: delete it, the budget only shrinks", surfaceBudgetDir, name, name)
		}
	}
	if sum == 0 {
		t.Fatal("the surface has no lines, so this read nothing")
	}
	t.Logf("internal/cli/cmd is %d lines of code in %d files", sum, len(seen))
}

// readSurfaceBudget is each source file's budget, from dir/<file>.txt: one
// number, with blank lines and # comments not counted. It returns what is
// wrong with a file: no number, more than one, or not a count.
func readSurfaceBudget(t *testing.T, dir string) (map[string]int, []string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	var faults []string
	for _, e := range ents {
		file := dir + "/" + e.Name()
		name, ok := strings.CutSuffix(e.Name(), ".go.txt")
		if e.IsDir() || !ok {
			faults = append(faults, fmt.Sprintf("%s is no budget: one <file>.go.txt per file of internal/cli/cmd", file))
			continue
		}
		nums := readLines(t, file)
		n := 0
		if len(nums) == 1 {
			n, err = strconv.Atoi(nums[0])
		}
		if len(nums) != 1 || err != nil || n < 1 {
			faults = append(faults, fmt.Sprintf("%s holds %q, want one number of lines", file, nums))
			continue
		}
		out[name+".go"] = n
	}
	return out, faults
}
