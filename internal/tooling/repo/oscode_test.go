package repo

// arch.ports.24's OS-code scan: a Go file
// outside testdata carries operating-system code when it has any of these kinds:
//
//   - name: a name go build reads as one system's (_GOOS, _GOOS_GOARCH), or that
//     ends in _unix or _other by convention, with or without _test;
//   - build: a //go:build line before the package clause that names a system,
//     negated or not, or unix;
//   - runtime: a read of runtime.GOOS or runtime.GOARCH, under any import name;
//   - proc: a constant string that holds a /proc/ path, "a" + "b" folded, at its start or after
//     a space or a quote, never below another folder;
//   - sysctl: a call or a program named sysctl or sysctlbyname, in any case;
//   - import: an import of syscall, golang.org/x/sys or gopsutil.
//
// Each such file has a row of gate/exemptions.yaml (exemptions_test.go), and the
// rows only fall: TestTheOSCodeRowsOnlyFall refuses a path the list at the
// merge base with origin/main does not hold, but the one grantedRow names. The check reads files as text and
// carries no system's code itself.

import (
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// goosTag is every system go build knows, and unix, which //go:build reads as a set of them.
var goosTag = regexp.MustCompile(`^(aix|android|darwin|dragonfly|freebsd|hurd|illumos|ios|js|linux|nacl|netbsd|openbsd|plan9|solaris|wasip1|windows|zos|unix)$`)

// osCodeName is a file named for a system, with an architecture or not, a test or not; _other
// is the convention's name for the systems a set of _GOOS files leaves out.
var osCodeName = regexp.MustCompile(`_(aix|android|darwin|dragonfly|freebsd|hurd|illumos|ios|js|linux|nacl|netbsd|openbsd|plan9|solaris|wasip1|windows|zos|unix|other)(_[a-z0-9]+)?(_test)?\.go$`)

// procPath is the folder a /proc/ path starts with, joined at run time so this file, which the
// scan reads too, holds no constant spelling of it.
func procPath() string { return strings.Join([]string{"/", "pro", "c/"}, "") }

// procIn is a /proc/ path in a string: at its start or after a character no path holds, so a
// path below a package named proc, internal/adapters/proc/args.go, is not one.
var procIn = regexp.MustCompile(`(^|[^A-Za-z0-9_.~/-])` + regexp.QuoteMeta(procPath()))

// sysctlProgram is the program's name, joined at run time for the reason procPath is.
func sysctlProgram() string { return strings.Join([]string{"sys", "ctl"}, "") }

// sysctlName is a call or a program named sysctl, in any case, with or without a by-name suffix.
var sysctlName = regexp.MustCompile(`(?i)(^|/)sysctl(byname)?$`)

// The kinds osCode reports, in the order it checks them.
const (
	kindName    = "name"
	kindBuild   = "build"
	kindRuntime = "runtime"
	kindProc    = "proc"
	kindSysctl  = "sysctl call"
	kindImport  = "import"
)

// osCode is the kinds of operating-system code rel's source carries, sorted, nil for none. A
// file that cannot be parsed, or whose //go:build line go build refuses, is an error: never a pass.
func osCode(rel string, src []byte) ([]string, error) {
	kinds := map[string]bool{}
	if osCodeName.MatchString(path.Base(rel)) {
		kinds[kindName] = true
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, rel, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	if err := buildKinds(file, kinds); err != nil {
		return nil, err
	}
	runtimes, dot := importKinds(file, kinds)
	ast.Inspect(file, func(n ast.Node) bool { return nodeKinds(n, runtimes, dot, kinds) })
	if len(kinds) == 0 {
		return nil, nil
	}
	return slices.Sorted(maps.Keys(kinds)), nil
}

// buildKinds marks build when a //go:build line before the package clause names a system,
// negated or not.
func buildKinds(file *ast.File, kinds map[string]bool) error {
	for _, g := range file.Comments {
		if g.Pos() >= file.Package {
			return nil
		}
		for _, c := range g.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			x, err := constraint.Parse(c.Text)
			if err != nil {
				return err
			}
			x.Eval(func(tag string) bool {
				if goosTag.MatchString(tag) {
					kinds[kindBuild] = true
				}
				return false
			})
		}
	}
	return nil
}

// importKinds marks import for an operating-system package, and is the names the file gives
// the runtime package, and whether a dot import brings its names in bare.
func importKinds(file *ast.File, kinds map[string]bool) (map[string]bool, bool) {
	runtimes, dot := map[string]bool{}, false
	for _, im := range file.Imports {
		p, err := strconv.Unquote(im.Path.Value)
		if err != nil {
			continue
		}
		if osImport(p) {
			kinds[kindImport] = true
		}
		if p != "runtime" {
			continue
		}
		switch {
		case im.Name == nil:
			runtimes["runtime"] = true
		case im.Name.Name == ".":
			dot = true
		case im.Name.Name != "_":
			runtimes[im.Name.Name] = true
		}
	}
	return runtimes, dot
}

// nodeKinds marks what one node of the file carries: a read of runtime.GOOS or GOARCH, a call
// named sysctl, and a constant string with a /proc/ path or the sysctl program. It is
// ast.Inspect's visit: false where a folded string's parts need no second look.
func nodeKinds(n ast.Node, runtimes map[string]bool, dot bool, kinds map[string]bool) bool {
	platform := func(name string) bool { return name == "GOOS" || name == "GOARCH" }
	switch x := n.(type) {
	case *ast.SelectorExpr:
		if id, ok := x.X.(*ast.Ident); ok && runtimes[id.Name] && platform(x.Sel.Name) {
			kinds[kindRuntime] = true
		}
	case *ast.Ident:
		if dot && platform(x.Name) {
			kinds[kindRuntime] = true
		}
	case *ast.CallExpr:
		name := ""
		switch f := x.Fun.(type) {
		case *ast.Ident:
			name = f.Name
		case *ast.SelectorExpr:
			name = f.Sel.Name
		}
		if sysctlName.MatchString(name) {
			kinds[kindSysctl] = true
		}
	case *ast.BinaryExpr, *ast.BasicLit:
		s, ok := foldString(x.(ast.Expr))
		if !ok {
			return true
		}
		if procIn.MatchString(s) {
			kinds[kindProc] = true
		}
		if sysctlName.MatchString(s) {
			kinds[kindSysctl] = true
		}
		return false
	}
	return true
}

// foldString is the value of a constant string expression: a string literal, a parenthesised
// one, or a + of such, so "/pro" + "c/" reads as one.
func foldString(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.ParenExpr:
		return foldString(x.X)
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		a, ok := foldString(x.X)
		if !ok {
			return "", false
		}
		b, ok := foldString(x.Y)
		return a + b, ok
	}
	return "", false
}

// osCodeFiles is every tracked Go file outside testdata that carries operating-system code, with
// its kinds.
func osCodeFiles(t *testing.T, tree map[string]treeFile) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for rel, f := range tree {
		if !strings.HasSuffix(rel, ".go") || strings.Contains(rel, "testdata/") {
			continue
		}
		kinds, err := osCode(rel, f.Data)
		if err != nil {
			t.Errorf("%s cannot be read as far as the scan needs, so it is a finding, not a pass: %v", rel, err)
			continue
		}
		if kinds != nil {
			out[rel] = kinds
		}
	}
	return out
}

// Each kind of operating-system code turns the scan red, planted in a file of its own,
// and a file that carries none, the same words in a comment or a field of another name, stays
// green.
//
// What it costs when this fails: a kind the scan stopped seeing lets a new file carry that
// system's code with no row and no ticket to take it out.
func TestTheOSCodeCheckSeesEachKindRed(t *testing.T) {
	t.Parallel()
	proc, ctl := procPath(), sysctlProgram()
	cases := []struct {
		name, rel, src, want string
	}{
		{"a system's file name", "x/a_linux.go", "package x\n", kindName},
		{"a system's test file name", "x/a_windows_test.go", "package x\n", kindName},
		{"a system and an architecture", "x/a_darwin_arm64.go", "package x\n", kindName},
		{"unix by convention", "x/a_unix.go", "package x\n", kindName},
		{"other by convention", "x/a_other.go", "package x\n", kindName},
		{"a build line naming a system", "x/a.go", "//go:build linux\n\npackage x\n", kindBuild},
		{"a negated build line", "x/a.go", "//go:build !windows && machine\n\npackage x\n", kindBuild},
		{"a build line naming unix", "x/a.go", "//go:build unix\n\npackage x\n", kindBuild},
		{"runtime.GOOS", "x/a.go", "package x\n\nimport \"runtime\"\n\nvar v = runtime.GOOS\n", kindRuntime},
		{"runtime.GOARCH by another name", "x/a.go", "package x\n\nimport rt \"runtime\"\n\nvar v = rt.GOARCH\n", kindRuntime},
		{"GOOS through a dot import", "x/a.go", "package x\n\nimport . \"runtime\"\n\nvar v = GOOS\n", kindRuntime},
		{"a proc path", "x/a.go", "package x\n\nvar v = " + strconv.Quote(proc+"self/stat") + "\n", kindProc},
		{"a proc path split by a +", "x/a.go", "package x\n\nvar v = " + strconv.Quote(proc[:3]) + " + " + strconv.Quote(proc[3:]+"1") + "\n", kindProc},
		{"a proc path in an error's words", "x/a.go", "package x\n\nvar v = " + strconv.Quote("open "+proc+"1/stat: denied") + "\n", kindProc},
		{"a call to sysctl", "x/a.go", "package x\n\nfunc f() { unix.Sysctl(\"x\") }\n", kindSysctl},
		{"the sysctl program", "x/a.go", "package x\n\nvar v = \"/usr/sbin/" + ctl + "\"\n", kindSysctl},
		{"an import of syscall", "x/a.go", "package x\n\nimport _ \"syscall\"\n", kindImport},
		{"an import of x/sys", "x/a.go", "package x\n\nimport _ \"golang.org/x/sys/unix\"\n", kindImport},
	}
	for _, c := range cases {
		got, err := osCode(c.rel, []byte(c.src))
		if err != nil || !slices.Contains(got, c.want) {
			t.Errorf("%s: the scan reads %v %v, want %s", c.name, got, err, c.want)
		}
	}
	clean := "// Package x reads runtime.GOOS and " + proc + " in a comment only.\npackage x\n\n" +
		"import \"runtime\"\n\nvar v = struct{ GOOS string }{}.GOOS\nvar n = runtime.NumCPU()\nvar s = \"linux\"\n" +
		"var p = " + strconv.Quote("internal/adapters"+proc+"args.go") + "\n"
	if got, err := osCode("x/linuxish.go", []byte(clean)); err != nil || got != nil {
		t.Errorf("the control, a file that carries no system's code, reads %v %v", got, err)
	}
	if _, err := osCode("x/a.go", []byte("//go:build linux &&\n\npackage x\n")); err == nil {
		t.Error("a //go:build line go build refuses reads as a pass")
	}
}

// Each kind, planted in the tree as a new file with no row, makes the exemptions check
// name that file: the scan and the rows meet, not only the scan alone.
//
// What it costs when this fails: the scan sees a kind and the rows' check never asks it.
func TestAPlantedOSFileWithNoRowIsRed(t *testing.T) {
	t.Parallel()
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	rows := exemptionRows(t, tree["gate/exemptions.yaml"].Data)
	ctl := sysctlProgram()
	plants := map[string]string{
		"internal/plant/a_linux_test.go": "package plant\n",
		"internal/plant/b.go":            "//go:build darwin\n\npackage plant\n",
		"internal/plant/c.go":            "package plant\n\nimport \"runtime\"\n\nvar v = runtime.GOOS\n",
		"internal/plant/d.go":            "package plant\n\nvar v = " + strconv.Quote(procPath()+"meminfo") + "\n",
		"internal/plant/e.go":            "package plant\n\nvar v = \"sys\" + \"" + ctl[3:] + "\"\n",
		"internal/plant/f.go":            "package plant\n\nimport _ \"syscall\"\n",
	}
	planted := maps.Clone(tree)
	for rel, src := range plants {
		planted[rel] = treeFile{Data: []byte(src)}
	}
	got := strings.Join(exemptionFindings(t, planted, rows), "\n")
	for rel := range plants {
		if !strings.Contains(got, rel+" carries operating-system code") {
			t.Errorf("planted %s, and the check did not name it:\n%s", rel, got)
		}
	}
	if clean := exemptionFindings(t, tree, rows); len(clean) != 0 {
		t.Logf("the tree itself has findings, which TestEveryOSFileHasAnExemptionRowAndEveryRowAFile reports: %d", len(clean))
	}
}

// osRowsMarker is the line the list carries: a base without it was counted by the
// older scan, so the list is held to it only once main has it.
const osRowsMarker = "# os-code:"

// grantedRow is the one path the list may add: skein job's block of a
// job's signals is built on macOS alone, since go-proc's sandbox links
// libcap/psx on Linux, which is C code the client may not hold. It ends, with
// its row and this grant, once go-proc's sandbox links no psx: the block is
// then one file for every system.
const grantedRow = "cmd/skein/wire_signalblock_darwin.go"

// addedRows are the paths of rows that had does not hold and nothing grants.
func addedRows(had map[string]bool, rows []exemptionRow) []string {
	var out []string
	for _, r := range rows {
		if p := r["path"]; !had[p] && p != grantedRow {
			out = append(out, p)
		}
	}
	return out
}

// The grant is one path: the same file for another system, one beside it and
// any other new row are still refused.
//
// What it costs when this fails: the grant for one file lets the next file
// that names a system in, and the list that was to only shrink grows.
func TestOnlyTheGrantedRowMayBeAdded(t *testing.T) {
	t.Parallel()
	had := map[string]bool{"internal/a_linux.go": true}
	refused := []string{"cmd/skein/wire_signalblock_linux.go", "cmd/skein/wire_proc_darwin.go", "internal/adapters/signalblock/wire_signalblock_darwin.go", ""}
	rows := []exemptionRow{{"path": "internal/a_linux.go"}, {"path": grantedRow}}
	for _, p := range refused {
		rows = append(rows, exemptionRow{"path": p})
	}
	if got := addedRows(had, rows); !slices.Equal(got, refused) {
		t.Errorf("refused %q, want %q", got, refused)
	}
}

// The rows only fall. A row's path that the list at the merge base of HEAD with origin/main
// does not hold is red, so an addition, a swap and a rename are refused, and a removal always
// passes. With no merge base (a tarball, a shallow clone, no origin/main), or a base whose list
// predates the scan, it says so and holds nothing.
//
// What it costs when this fails: a branch adds a file that names a system and a row beside it,
// and the list that was to only shrink grows.
func TestTheOSCodeRowsOnlyFall(t *testing.T) {
	t.Parallel()
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..", "..")
	git := func(args ...string) (string, int) {
		out, code := isolate.Exec(t, root, testkit.Clean(os.Environ()), "", "git", args...)
		return strings.TrimSpace(out), code
	}
	base, code := git("merge-base", "HEAD", "refs/remotes/origin/main")
	if code != 0 {
		t.Logf("no merge base with origin/main, so the rows have no list to be held to: %s", base)
		return
	}
	old, code := git("show", base+":gate/exemptions.yaml")
	if code != 0 || !strings.Contains(old, osRowsMarker) {
		t.Logf("the list at %s predates the OS-code scan, so it holds nothing", base)
		return
	}
	had := map[string]bool{}
	for _, r := range exemptionRows(t, []byte(old)) {
		had[r["path"]] = true
	}
	for _, p := range addedRows(had, exemptionRows(t, tree["gate/exemptions.yaml"].Data)) {
		t.Errorf("gate/exemptions.yaml adds %s, which the list at the merge base %s does not hold: the rows only fall. Move the system's code to the platform library that covers it, or ask the platform lane for one", p, base)
	}
}
