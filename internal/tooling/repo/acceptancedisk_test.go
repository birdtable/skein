package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
)

// diskFixture is the acceptance fixture that holds the floor's line.
const diskFixture = "internal/tooling/acceptance/enginetest/enginetest.go"

// diskFloorLeft are the acceptance files that write a machine.toml without
// enginetest's DiskOff, each with why the host's free disk can't decide it.
// A case that tests the floor sets [disk] itself and is named here.
var diskFloorLeft = map[string]string{ //nolint:gochecknoglobals // the table the test reads
	"internal/tooling/acceptance/badroster_test.go":            "a broken machine.toml that check refuses: nothing starts",
	"internal/tooling/acceptance/edges_test.go":                "appends [notify] to the file fleetMachine's Engine wrote, which holds DiskOff",
	"internal/tooling/acceptance/enginerestore_test.go":        "appends [backup] to the file its Engine wrote, which holds DiskOff",
	"internal/tooling/acceptance/fullauto_limit_test.go":       "appends [accounts], [guards] and [notify] to the file its Engine wrote, which holds DiskOff",
	"internal/tooling/acceptance/fullauto_prune_test.go":       "appends disk.prune_every to the file its Engine wrote, which holds DiskOff",
	"internal/tooling/acceptance/fullauto_prune_floor_test.go": "tests the floor: raises the DiskOff line of the file its Engine wrote to 999T, so builder queues on it",
	"internal/tooling/acceptance/fullauto_slot_test.go":        "appends its heavy slot to the file its Engine wrote, which holds DiskOff",
	"internal/tooling/acceptance/fullauto_stall_test.go":       "appends [notify] to the file its Engine wrote, which holds DiskOff",
	"internal/tooling/acceptance/sendcalls_test.go":            "sets the floor to 900000G, past any disk, so the wake a send plans starts nothing",
	"internal/tooling/acceptance/unknown_launcher_test.go":     "check names machine.toml's lines by number; its plans differ only by launcher, on one disk",
}

// An acceptance case's machine.toml turns the disk guard's floor off,
// unless the case tests the floor: enginetest's DiskOff is a line that
// turns it off, the Engine's fixture writes it, and every file that writes
// a machine.toml goes through enginetest.Machine or is named in
// diskFloorLeft with why.
//
// What it costs when this fails: a case passes or fails with the free disk
// of the machine the suite runs on, under skein's 20G default floor, so a
// full disk reads as a broken change.
func TestAcceptanceMachineFilesTurnTheDiskFloorOff(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	fixture, ok := tree[diskFixture]
	if !ok {
		t.Fatalf("%s is not in the tree", diskFixture)
	}
	off := diskOff(t, diskFixture, fixture.Data)
	c, err := rostertree.ParseMachine("machine.toml", []byte(off+"\ncap = 1\n"))
	if err != nil || c.DiskLimits() != nil {
		t.Fatalf("enginetest.DiskOff, %q, does not turn the floor off: %v, %+v", off, err, c.DiskLimits())
	}
	if !strings.Contains(string(fixture.Data), `[]byte(DiskOff+"\n"+string(was))`) {
		t.Errorf("%s: MachineOfItsOwn writes the Engine's machine.toml without DiskOff", diskFixture)
	}
	var writers []string
	for _, rel := range filesIn(t, func(rel string) bool {
		return strings.HasPrefix(rel, "internal/tooling/acceptance/") && strings.HasSuffix(rel, ".go") && rel != diskFixture
	}) {
		src := tree[rel].Data
		if !writesMachine(t, rel, src) {
			continue
		}
		writers = append(writers, rel)
		if why, ok := diskFloorLeft[rel]; ok {
			if why == "" {
				t.Errorf("%s: its row in diskFloorLeft says no reason", rel)
			}
			continue
		}
		if !namesMachine(t, rel, src) {
			t.Errorf("%s writes a machine.toml without enginetest.Machine: the disk floor is the host's; write it through enginetest.Machine, or name the file in diskFloorLeft with why", rel)
		}
	}
	for f := range diskFloorLeft {
		if !slices.Contains(writers, f) {
			t.Errorf("diskFloorLeft names %s, which writes no machine.toml: take its row out", f)
		}
	}
}

// diskOff is the value of the DiskOff constant in src, the Go file at path.
func diskOff(t *testing.T, path string, src []byte) string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var v string
	ast.Inspect(f, func(n ast.Node) bool {
		s, ok := n.(*ast.ValueSpec)
		if !ok || len(s.Names) != 1 || s.Names[0].Name != "DiskOff" || len(s.Values) != 1 {
			return true
		}
		if l, ok := s.Values[0].(*ast.BasicLit); ok {
			v, _ = strconv.Unquote(l.Value)
		}
		return false
	})
	if v == "" {
		t.Fatalf("%s holds no DiskOff string constant", path)
	}
	return v
}

// writesMachine is whether src, the Go file at path, names a machine.toml's path
// and writes a file.
func writesMachine(t *testing.T, path string, src []byte) bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	named, writes := false, false
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			if v, err := strconv.Unquote(x.Value); x.Kind == token.STRING && err == nil && (v == "machine.toml" || strings.HasSuffix(v, "/machine.toml")) {
				named = true
			}
		case *ast.SelectorExpr:
			if id, ok := x.X.(*ast.Ident); ok && id.Name == "os" && (x.Sel.Name == "WriteFile" || x.Sel.Name == "OpenFile") {
				writes = true
			}
		}
		return true
	})
	return named && writes
}

// namesMachine is whether src, the Go file at path, calls enginetest.Machine.
func namesMachine(t *testing.T, path string, src []byte) bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := s.X.(*ast.Ident); ok && id.Name == "enginetest" && s.Sel.Name == "Machine" {
				found = true
			}
		}
		return !found
	})
	return found
}
