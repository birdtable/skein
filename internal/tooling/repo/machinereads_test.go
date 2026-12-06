package repo

// #3080: a test reads the machine, its processes,
// its network, its home folder, /proc, a git or go child or the wall clock,
// only in a machine place: an adapter, clitest, the acceptance suite, e2e,
// or a file under the build constraint machine. Go answers a test from its
// cache only when the test reads nothing the cache cannot see, and every
// test runs with -count=1 today because some do. The packages that break
// the rule start in testdata/machine-reads/<package>.txt, a line per read,
// "<file> <call>", and the files only shrink. SKEIN_GOLDEN=write writes
// them from the code.

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const machineReadsDir = "testdata/machine-reads"

// machineCalls are the reads, by import path and name: a child process,
// the network, the home folder and the wall clock.
var machineCalls = map[string][]string{
	"os/exec": {"Command", "CommandContext", "LookPath"},
	"net":     {"Dial", "DialTimeout", "DialTCP", "DialUDP", "DialUnix", "Listen", "ListenTCP", "ListenUDP", "ListenUnix", "ListenPacket", "LookupHost", "LookupIP", "LookupAddr"},
	"os":      {"UserHomeDir"},
	"time":    {"Since", "Until"},
}

// A machineRead is one read in a test file: its line and what it calls.
type machineRead struct {
	line int
	call string
}

// machineReads is every read in the test file named file, src its source;
// none for a file under the build constraint machine.
func machineReads(file string, src []byte) ([]machineRead, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	if taggedMachine(f) {
		return nil, nil
	}
	names := map[string]string{} // the file's name for each import path machineCalls holds
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if _, ok := machineCalls[p]; !ok {
			continue
		}
		name := path.Base(p)
		if im.Name != nil {
			name = im.Name.Name
		}
		names[name] = p
	}
	var out []machineRead
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Obj != nil { // a local variable, not a package
				return true
			}
			if p, ok := names[id.Name]; ok && slices.Contains(machineCalls[p], sel.Sel.Name) {
				out = append(out, machineRead{fset.Position(n.Pos()).Line, path.Base(p) + "." + sel.Sel.Name})
			}
		case *ast.BasicLit:
			if s, err := strconv.Unquote(n.Value); n.Kind == token.STRING && err == nil && (s == "/proc" || strings.HasPrefix(s, "/proc/")) {
				out = append(out, machineRead{fset.Position(n.Pos()).Line, "/proc"})
			}
		}
		return true
	})
	return out, nil
}

// taggedMachine is whether f builds only under the constraint machine.
func taggedMachine(f *ast.File) bool {
	for _, g := range f.Comments {
		if g.Pos() > f.Package {
			break
		}
		for _, c := range g.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			x, err := constraint.Parse(c.Text)
			if err != nil {
				return false
			}
			return x.Eval(func(tag string) bool { return tag == "machine" }) && !x.Eval(func(string) bool { return false })
		}
	}
	return false
}

// machinePlace is whether the package in dir may read the machine in its
// tests: an adapter, by its folder or its legacy place, clitest, the
// acceptance suite, e2e, or the stand-ins, whose tests run each stand-in as
// the program it stands in for is run (#3561).
func machinePlace(dir string) bool {
	for _, d := range []string{"internal/tooling/clitest", "internal/tooling/acceptance", "internal/tooling/standin", "e2e"} {
		if dir == d || strings.HasPrefix(dir, d+"/") {
			return true
		}
	}
	p, ok, _ := placeOf(dir, legacy)
	return ok && p.layer == adapters
}

// machineFaults is what the reads, by package directory and as
// "<file> <call>" lines with where each is, break against baseline, the same
// lines by package directory: a read the baseline does not hold, named by
// file and line, and a baseline line no read makes, which is to go.
func machineFaults(reads map[string][]machineLine, baseline map[string][]string) []string {
	var out []string
	dirs := map[string]bool{}
	for d := range reads {
		dirs[d] = true
	}
	for d := range baseline {
		dirs[d] = true
	}
	for d := range dirs {
		held := map[string]int{}
		for _, l := range baseline[d] {
			held[l]++
		}
		for _, r := range reads[d] {
			if held[r.line] > 0 {
				held[r.line]--
				continue
			}
			out = append(out, fmt.Sprintf("%s reads the machine (%s) in a test outside a machine place: move it to an adapter, clitest, the acceptance suite or a file under //go:build machine, or hand it the reading (testing target rule 13)",
				r.at, strings.SplitN(r.line, " ", 2)[1]))
		}
		for l, n := range held {
			for range n {
				out = append(out, fmt.Sprintf("%s/%s holds %q, which no test reads now: delete the line, the baseline only shrinks", machineReadsDir, shardName(d), l))
			}
		}
	}
	slices.Sort(out)
	return out
}

// A machineLine is one read as the baseline writes it, and where it is.
type machineLine struct {
	line string // "alive_test.go exec.Command"
	at   string // "internal/proc/alive_test.go:42"
}

// readMachineBaseline is every line of dir's shards by the package
// directory each names, and what is wrong with the folder.
func readMachineBaseline(dir string) (map[string][]string, []string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, []string{err.Error()}
	}
	out := map[string][]string{}
	var faults []string
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			faults = append(faults, fmt.Sprintf("%s/%s is no shard: one <package directory>.txt per package", dir, e.Name()))
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // a tracked file of the repo
		if err != nil {
			faults = append(faults, err.Error())
			continue
		}
		pkg := ""
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			switch {
			case strings.HasPrefix(l, "# package "):
				pkg = strings.TrimPrefix(l, "# package ")
			case l != "" && !strings.HasPrefix(l, "#"):
				out[pkg] = append(out[pkg], l)
			}
		}
		if pkg == "" || shardName(pkg) != e.Name() {
			faults = append(faults, fmt.Sprintf("%s/%s names no package of its name in a \"# package <directory>\" line", dir, e.Name()))
		}
	}
	return out, faults
}

// What it costs when this fails: a test that reads processes, the network,
// the home folder or the clock lands outside a machine place, and the suite
// can never be answered from Go's cache, so every run pays for all of it.
func TestOnlyMachineTestsReadTheMachine(t *testing.T) {
	reads := map[string][]machineLine{}
	tree := repoTree(t)
	for _, p := range filesIn(t, func(rel string) bool {
		return strings.HasSuffix(rel, "_test.go") && !strings.Contains(rel, "/testdata/")
	}) {
		dir := path.Dir(p)
		if machinePlace(dir) {
			continue
		}
		rs, err := machineReads(p, tree[p].Data)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rs {
			reads[dir] = append(reads[dir], machineLine{line: path.Base(p) + " " + r.call, at: fmt.Sprintf("%s:%d", p, r.line)})
		}
	}
	if len(reads) == 0 {
		t.Fatal("no test outside a machine place reads the machine, so this read nothing: if that is so, delete the baseline and this guard")
	}
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		writeMachineBaseline(t, reads)
		return
	}
	baseline, faults := readMachineBaseline(machineReadsDir)
	for _, f := range slices.Concat(faults, machineFaults(reads, baseline)) {
		t.Error(f)
	}
}

// writeMachineBaseline writes reads as the folder's shards, one per package.
func writeMachineBaseline(t *testing.T, reads map[string][]machineLine) {
	t.Helper()
	if err := os.RemoveAll(machineReadsDir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(machineReadsDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for d, rs := range reads {
		lines := make([]string, len(rs))
		for i, r := range rs {
			lines[i] = r.line
		}
		slices.Sort(lines)
		body := "# package " + d + "\n# Each read of the machine in this package's tests, outside a machine place: only able to go down (TestOnlyMachineTestsReadTheMachine).\n" + strings.Join(lines, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(machineReadsDir, shardName(d)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// The rule against planted sources: each read found by its call and line,
// a local variable named like a package not taken for one, a file under
// //go:build machine exempt; and the ratchet finding a new read by file and
// line and a baseline line no read makes.
func TestMachineReadsFindsEachReadAndTheRatchetOnlyShrinks(t *testing.T) {
	src := "package x\n\nimport (\n\t\"net\"\n\tx \"os/exec\"\n\t\"os\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestA(t *testing.T) {\n\t_ = x.Command(\"ps\")\n\t_, _ = net.Dial(\"tcp\", \"box:1\")\n\t_, _ = os.UserHomeDir()\n\t_, _ = os.ReadFile(\"/proc/1/stat\")\n\tif time.Since(time.Now()) > time.Second {\n\t}\n\ttime := struct{ Since func() int }{}\n\t_ = time.Since()\n}\n"
	got, err := machineReads("x_test.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []machineRead{{12, "exec.Command"}, {13, "net.Dial"}, {14, "os.UserHomeDir"}, {15, "/proc"}, {16, "time.Since"}}
	if !slices.Equal(got, want) {
		t.Errorf("found %v, want %v", got, want)
	}
	if got, _ := machineReads("x_test.go", []byte("//go:build machine\n\n"+src)); got != nil {
		t.Errorf("a file under //go:build machine: %v", got)
	}
	if got, _ := machineReads("x_test.go", []byte("//go:build !machine\n\n"+src)); len(got) != len(want) {
		t.Errorf("a file under //go:build !machine is not a machine file: %v", got)
	}
	faults := machineFaults(map[string][]machineLine{"internal/domain/guard": {{"guard_test.go exec.Command", "internal/domain/guard/guard_test.go:9"}}},
		map[string][]string{"internal/domain/guard": {"guard_test.go time.Since"}})
	wantFaults := []string{
		"internal/domain/guard/guard_test.go:9 reads the machine (exec.Command) in a test outside a machine place: move it to an adapter, clitest, the acceptance suite or a file under //go:build machine, or hand it the reading (testing target rule 13)",
		`testdata/machine-reads/domain-guard.txt holds "guard_test.go time.Since", which no test reads now: delete the line, the baseline only shrinks`,
	}
	if !slices.Equal(faults, wantFaults) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(faults, "\n"), strings.Join(wantFaults, "\n"))
	}
	if !machinePlace("internal/adapters/proc") || !machinePlace("internal/tooling/acceptance") || !machinePlace("internal/tooling/standin") || machinePlace("internal/domain/guard") {
		t.Error("the machine places are not where rule 13 draws them")
	}
}
