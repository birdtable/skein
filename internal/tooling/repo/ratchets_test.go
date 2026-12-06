package repo

// Two of the layers' rules over the code that ships, each with a baseline
// of today's offenders that only shrinks, as the layer test's does. The
// file rule: the os package's file calls are only under adapters/, facts/
// and tooling/, so a surface, the application or the domain reads and
// writes a file through a store or an adapter, since the structure enforces
// the layers. The vendor lint: no vendor's word in the non-test code
// of L2 to L5, so the core names no runtime, launcher or account source.
//
// Each baseline is a folder of one file per source file,
// testdata/file-baseline/<dir>/<file>.txt and
// testdata/vendor-baseline/<dir>/<file>.txt, <dir> the directory below
// internal/ with its slashes hyphens, each holding that file's "path count"
// line, so two tickets on different files edit different baseline files. A
// file with no line is refused, so the folders only shrink.
// testdata/split-count-baseline.sh wrote them from the per-package files
// they replace.

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fileCalls are the os package's functions that touch the file system.
var fileCalls = []string{
	"Chmod", "Chtimes", "Create", "CreateTemp", "DirFS", "Link", "Lstat", "Mkdir", "MkdirAll", "MkdirTemp",
	"Open", "OpenFile", "ReadDir", "ReadFile", "Readlink", "Remove", "RemoveAll", "Rename", "Stat",
	"Symlink", "Truncate", "WriteFile",
}

// vendorWord is a vendor's name as a word, in any case.
var vendorWord = regexp.MustCompile(`(?i)\b(claude|anthropic|cswap|tmux|superset|ntfy|gh|codex|gemini|copilot)\b`)

// A header is a Go file's package clause and import declarations, read
// through go/parser: the lines a file split adds and that hold no code, so
// neither the surface's line budget nor the vendor lint counts them.
// spans are their byte ranges; first and last are the lines from the package
// clause through the last import's end, the stretch where only a comment
// line still counts.
type header struct {
	spans       [][2]int
	first, last int
}

// headerOf is src's header.
func headerOf(name string, src []byte) (header, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ImportsOnly|parser.SkipObjectResolution|parser.ParseComments)
	if err != nil {
		return header{}, err
	}
	file := fset.File(f.Pos())
	h := header{spans: [][2]int{{file.Offset(f.Package), file.Offset(f.Name.End())}}, first: fset.Position(f.Package).Line}
	h.last = fset.Position(f.Name.End()).Line
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
			h.spans = append(h.spans, [2]int{file.Offset(g.Pos()), file.Offset(g.End())})
			h.last = fset.Position(g.End()).Line
		}
	}
	return h, nil
}

// withoutHeader is src with its header's bytes blanked and its newlines
// kept, for the vendor lint: a word in an import path is no vendor call.
func withoutHeader(name string, src []byte) ([]byte, error) {
	h, err := headerOf(name, src)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(src)
	for _, s := range h.spans {
		for i := s[0]; i < s[1]; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	return out, nil
}

// codeLines is src's lines less its header's: from the package clause
// through the last import, only a comment line counts, and every line
// before and after does. A function moved to a file of its own is counted
// once with the blank line before it, as it was where it came from.
func codeLines(name string, src []byte) (int, error) {
	h, err := headerOf(name, src)
	if err != nil {
		return 0, err
	}
	n := 0
	for i, line := range strings.Split(strings.TrimSuffix(string(src), "\n"), "\n") {
		if l := i + 1; l < h.first || l > h.last || strings.HasPrefix(strings.TrimSpace(line), "//") {
			n++
		}
	}
	return n, nil
}

// osFileUses is how many times src names one of fileCalls through its
// import of os.
func osFileUses(name string, src []byte) (int, error) {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
	if err != nil {
		return 0, err
	}
	as := ""
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p == "os" { //nolint:errcheck // a parsed import's path is quoted
			as = "os"
			if im.Name != nil {
				as = im.Name.Name
			}
		}
	}
	if as == "" {
		return 0, nil
	}
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		if s, ok := node.(*ast.SelectorExpr); ok {
			if x, ok := s.X.(*ast.Ident); ok && x.Name == as && slices.Contains(fileCalls, s.Sel.Name) {
				n++
			}
		}
		return true
	})
	return n, nil
}

// countShard is the file of folder a path's line is in: a folder of its
// directory below internal/ (the slashes hyphens), and in it a file named
// for the source file, so a change to one source file edits only its own.
func countShard(folder, p string) string {
	return folder + "/" + strings.ReplaceAll(strings.TrimPrefix(path.Dir(p), "internal/"), "/", "-") + "/" + path.Base(p) + ".txt"
}

// ratchetFaults compares counts, a file's path to its count today, with
// baseline, a path to the count it may not pass, the lines of folder's
// shards. A file past its line, or with no line, fails; so does a line
// above what its file has now, which is lowered, and a line for a file
// with none, which is deleted. Each fault names the shard.
func ratchetFaults(what, folder string, counts, baseline map[string]int) []string {
	var out []string
	for p, n := range counts {
		file := countShard(folder, p)
		switch held, ok := baseline[p]; {
		case !ok:
			out = append(out, fmt.Sprintf("%s has %d %s, and %s holds none for it: take them out", p, n, what, file))
		case n > held:
			out = append(out, fmt.Sprintf("%s has %d %s, past the %d %s holds for it: take the new ones out", p, n, what, held, file))
		case n < held:
			out = append(out, fmt.Sprintf("%s has %d %s now, and %s holds %d: lower its line to %d, the baseline only shrinks", p, n, what, file, held, n))
		}
	}
	for p := range baseline {
		if _, ok := counts[p]; !ok {
			out = append(out, fmt.Sprintf("%s holds %s, which has no %s now: delete its line, the baseline only shrinks", countShard(folder, p), p, what))
		}
	}
	slices.Sort(out)
	return out
}

// readCounts is every "path count" line of dir's shards, one file to a
// source file at dir/<package directory>/<file>.txt, and what is wrong with
// a shard: a file with no line, a line that is not a path and a count, a
// path in another source file's shard, a path twice, or anything in dir that
// is not a shard. Blank lines and # comments are not lines.
func readCounts(dir string) (map[string]int, []string) {
	pkgs, err := os.ReadDir(dir)
	if err != nil {
		return nil, []string{err.Error()}
	}
	out := map[string]int{}
	var faults []string
	for _, pk := range pkgs {
		if !pk.IsDir() {
			faults = append(faults, fmt.Sprintf("%s/%s is no shard: one <package directory>/<file>.txt per source file", dir, pk.Name()))
			continue
		}
		ents, err := os.ReadDir(filepath.Join(dir, pk.Name()))
		if err != nil {
			faults = append(faults, err.Error())
			continue
		}
		for _, e := range ents {
			file := dir + "/" + pk.Name() + "/" + e.Name()
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
				faults = append(faults, fmt.Sprintf("%s is no shard: one <package directory>/<file>.txt per source file", file))
				continue
			}
			faults = append(faults, readShard(dir, file, out)...)
		}
	}
	return out, faults
}

// readShard adds the lines of one shard to out, and returns what is wrong
// with it.
func readShard(dir, file string, out map[string]int) []string {
	b, err := os.ReadFile(filepath.FromSlash(file)) //nolint:gosec // a tracked file of the repo
	if err != nil {
		return []string{err.Error()}
	}
	var faults []string
	lines := 0
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		lines++
		p, n, ok := strings.Cut(l, " ")
		c, err := strconv.Atoi(strings.TrimSpace(n))
		_, twice := out[p]
		switch {
		case !ok || err != nil || c < 1:
			faults = append(faults, fmt.Sprintf("%s: %q is not a path and a count", file, l))
		case countShard(dir, p) != file:
			faults = append(faults, fmt.Sprintf("%s holds %s, whose line is in %s", file, p, countShard(dir, p)))
		case twice:
			faults = append(faults, fmt.Sprintf("%s holds %s twice: one line to a path", file, p))
		default:
			out[p] = c
		}
	}
	if lines == 0 {
		faults = append(faults, fmt.Sprintf("%s holds no line: delete the file, the baseline only shrinks", file))
	}
	return faults
}

// shipped calls each non-test Go file of a package placed in one of layers,
// by its path below the module, with its source.
func shipped(t *testing.T, layers []int, each func(path string, src []byte)) {
	t.Helper()
	module, imports := goImports(t)
	for pkg := range imports {
		rel := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")
		p, ok, _ := placeOf(rel, legacy)
		if !ok || !slices.Contains(layers, p.layer) {
			continue
		}
		dir := filepath.Join("..", "..", "..", filepath.FromSlash(rel))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			src, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			each(rel+"/"+e.Name(), src)
		}
	}
}

// What it costs when this fails: a command or a decision opens a file
// itself, and the one writer per file and the store a test can fake
// are bypassed one call at a time.
func TestOnlyTheStoresAndAdaptersTouchFiles(t *testing.T) {
	counts := map[string]int{}
	shipped(t, []int{kernel, domain, app, surfaces, binary}, func(path string, src []byte) {
		n, err := osFileUses(path, src)
		if err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			counts[path] = n
		}
	})
	if len(counts) == 0 {
		t.Fatal("no file calls found above the stores, so this read nothing")
	}
	baseline, faults := readCounts("testdata/file-baseline")
	if len(baseline) == 0 {
		t.Fatalf("testdata/file-baseline holds no line, so this checked nothing: %v", faults)
	}
	for _, f := range slices.Concat(faults, ratchetFaults("os file calls", "testdata/file-baseline", counts, baseline)) {
		t.Error(f)
	}
}

// What it costs when this fails: the core names a runtime or a launcher
// again, and a second one can no longer slot in beside it.
func TestTheCoreNamesNoVendor(t *testing.T) {
	counts := map[string]int{}
	shipped(t, []int{facts, domain, app, surfaces}, func(path string, src []byte) {
		code, err := withoutHeader(path, src)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(vendorWord.FindAllIndex(code, -1)); n > 0 {
			counts[path] = n
		}
	})
	if len(counts) == 0 {
		t.Fatal("no vendor word found in the core, so this read nothing")
	}
	baseline, faults := readCounts("testdata/vendor-baseline")
	if len(baseline) == 0 {
		t.Fatalf("testdata/vendor-baseline holds no line, so this checked nothing: %v", faults)
	}
	for _, f := range slices.Concat(faults, ratchetFaults("vendor words", "testdata/vendor-baseline", counts, baseline)) {
		t.Error(f)
	}
}

// A file's package clause and imports are counted by neither the
// line budget nor the vendor lint, so a function moved to a file of its own
// leaves both where they were; a vendor word in code or a comment still
// counts, and so does every line of code.
//
// What it costs when this fails: every split of a big surface file pushes
// the budget it sits on over, and the split is refused or the budget raised.
func TestAFileSplitMovesNeitherCount(t *testing.T) {
	one := "package x\n\n// What x holds.\n\nimport (\n\t\"context\"\n\n\t\"example.com/runtime/claude\"\n)\n\nfunc a(ctx context.Context) { claude.Run(ctx) }\n\n// b asks tmux.\nfunc b(ctx context.Context) {\n\tclaude.Run(ctx)\n}\n"
	left := "package x\n\n// What x holds.\n\nimport (\n\t\"context\"\n\n\t\"example.com/runtime/claude\"\n)\n\nfunc a(ctx context.Context) { claude.Run(ctx) }\n"
	moved := "package x\n\nimport (\n\t\"context\"\n\n\t\"example.com/runtime/claude\"\n)\n\n// b asks tmux.\nfunc b(ctx context.Context) {\n\tclaude.Run(ctx)\n}\n"
	lines := func(src string) int {
		n, err := codeLines("x.go", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	words := func(src string) int {
		code, err := withoutHeader("x.go", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return len(vendorWord.FindAllIndex(code, -1))
	}
	if got, want := lines(left)+lines(moved), lines(one); got != want {
		t.Errorf("split into two files: %d lines, one file: %d", got, want)
	}
	if got, want := words(left)+words(moved), words(one); got != want || want != 3 {
		t.Errorf("split into two files: %d vendor words, one file: %d, want 3 in code and a comment", got, want)
	}
	if lines(one) != 8 {
		t.Errorf("one file counts %d lines, want 8: the file comment, the blank after the imports and the code", lines(one))
	}
}

// The two scanners and the ratchet, against planted sources and counts.
func TestTheRatchetsFindWhatGrew(t *testing.T) {
	src := []byte("package x\n\nimport fs \"os\"\n\n// os.ReadFile in a comment is not a call.\nfunc f() { _, _ = fs.ReadFile(\"a\"); _ = fs.Getenv(\"b\"); g(fs.Stat) }\n")
	if n, err := osFileUses("x.go", src); err != nil || n != 2 {
		t.Errorf("os file uses = %d, %v; want 2", n, err)
	}
	if n, _ := osFileUses("y.go", []byte("package y\n\nfunc f() { os.ReadFile(\"a\") }\n")); n != 0 { //nolint:errcheck // a planted file
		t.Errorf("a file that does not import os has %d", n)
	}
	if got := vendorWord.FindAllString("Claude's list, a tmux pane, ghost, the gh CLI, ghs", -1); !slices.Equal(got, []string{"Claude", "tmux", "gh"}) {
		t.Errorf("vendor words: %v", got)
	}
	got := ratchetFaults("os file calls", "b",
		map[string]int{"internal/x/a.go": 2, "internal/x/b.go": 3, "internal/x/y/c.go": 1, "internal/x/d.go": 1},
		map[string]int{"internal/x/a.go": 2, "internal/x/b.go": 2, "internal/x/y/c.go": 4, "internal/x/e.go": 1})
	want := []string{
		"b/x/e.go.txt holds internal/x/e.go, which has no os file calls now: delete its line, the baseline only shrinks",
		"internal/x/b.go has 3 os file calls, past the 2 b/x/b.go.txt holds for it: take the new ones out",
		"internal/x/d.go has 1 os file calls, and b/x/d.go.txt holds none for it: take them out",
		"internal/x/y/c.go has 1 os file calls now, and b/x-y/c.go.txt holds 4: lower its line to 1, the baseline only shrinks",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Each shard of a count baseline holds its own source file's
// line. A file with no line, a line that is not a path and a count, a path
// in another file's shard, a path twice and a file that is not a shard are
// each refused, naming the file; what is right reads as it did.
//
// What it costs when this fails: a shard emptied by a move stays behind, or
// two tickets' lines share a file again and collide.
func TestACountShardHoldsItsOwnDirectorysLines(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("cli-cmd/add.go.txt", "internal/cli/cmd/add.go 6\n")
	put("cli-cmd/adopt.go.txt", "internal/cli/cmd/adopt.go 3\ninternal/cli/cmd/add.go 2\n")
	put("hook/hook.go.txt", "# a comment is no line\n\n")
	put("plan/plan.go.txt", "internal/plan/plan.go 2\ninternal/plan/plan.go 1\n")
	put("plan/apply.go.txt", "internal/plan/apply.go many\n")
	put("view-read/watch.go.txt", "internal/view/read/read.go 4\n")
	put("notes.md", "a stray file\n")
	got, faults := readCounts(dir)
	if len(got) != 3 || got["internal/cli/cmd/add.go"] != 6 || got["internal/cli/cmd/adopt.go"] != 3 || got["internal/plan/plan.go"] != 2 {
		t.Errorf("read %v, want the three right lines", got)
	}
	for _, want := range []string{
		"hook.go.txt holds no line: delete the file",
		`apply.go.txt: "internal/plan/apply.go many" is not a path and a count`,
		"plan.go.txt holds internal/plan/plan.go twice",
		"adopt.go.txt holds internal/cli/cmd/add.go, whose line is in " + dir + "/cli-cmd/add.go.txt",
		"watch.go.txt holds internal/view/read/read.go, whose line is in " + dir + "/view-read/read.go.txt",
		"notes.md is no shard",
	} {
		if !slices.ContainsFunc(faults, func(f string) bool { return strings.Contains(f, want) }) {
			t.Errorf("no fault says %q:\n%s", want, strings.Join(faults, "\n"))
		}
	}
	if len(faults) != 6 {
		t.Errorf("%d faults, want 6:\n%s", len(faults), strings.Join(faults, "\n"))
	}
	// And the shards the repo holds, so a line in the wrong file reds here too.
	for _, dir := range []string{"testdata/file-baseline", "testdata/vendor-baseline"} {
		if _, faults := readCounts(dir); len(faults) > 0 {
			t.Errorf("%s:\n%s", dir, strings.Join(faults, "\n"))
		}
	}
}
