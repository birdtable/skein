package repo

import (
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

// skeinDir is the binary's package, which alone names both the commands
// and the adapters.
var skeinDir = filepath.Join("..", "..", "..", "cmd", "skein")

// The binary wires each adapter from a file of its own,
// wire_<adapter>.go, in an init, so wiring an adapter adds a file and edits
// neither main.go nor another adapter's. main.go imports no adapter, every
// other file is a wire_<adapter>.go, and each wires one adapter, the one it
// is named for: one package below internal/adapters/, or a package not
// moved there (testdata/legacy) that is its namesake. A package not moved into its layer that a wiring only
// names a type of, as launcher and machine are for the remote door, is no
// second adapter.
//
// What it costs when this fails: every ticket that wires an adapter edits
// main.go's one import block and its one wire(), and any two in one train
// conflict there (the hub, 1 Nov: train M).
func TestTheBinaryWiresEachAdapterInItsOwnFile(t *testing.T) {
	module, _ := goImports(t)
	files, err := filepath.Glob(filepath.Join(skeinDir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	wires := 0
	for _, f := range files {
		name := filepath.Base(f)
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // the module's own source
		if err != nil {
			t.Fatal(err)
		}
		for _, fault := range wiringFaults(module, name, src) {
			t.Error(fault)
		}
		if name != "main.go" {
			wires++
		}
	}
	if wires == 0 {
		t.Fatal("cmd/skein holds no wire_<adapter>.go, so this checked nothing")
	}
}

// wiringFaults is what is wrong with name, one file of cmd/skein: an
// adapter in main.go, a file that is no wire_<adapter>.go, or a wire file
// that wires other than its one namesake adapter.
func wiringFaults(module, name string, src []byte) []string {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
	if err != nil {
		return []string{err.Error()}
	}
	want, isWire := strings.CutSuffix(strings.TrimPrefix(name, "wire_"), ".go")
	isWire = isWire && strings.HasPrefix(name, "wire_")
	var named, wired []string
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value) //nolint:errcheck // a parsed import's path is quoted
		rel, ours := strings.CutPrefix(p, module+"/")
		if !ours {
			continue
		}
		pl, ok, _ := placeOf(rel, legacy)
		// A store that implements a port the binary wires (facts/inbox for
		// spec.Inbox) is wired from its own file like an adapter.
		if !ok || (pl.layer != adapters && pl.layer != facts) {
			continue
		}
		named = append(named, rel)
		if strings.HasPrefix(rel, "internal/adapters/") || path.Base(rel) == want {
			wired = append(wired, rel)
		}
	}
	switch {
	case name == "main.go":
		if len(named) > 0 {
			return []string{"cmd/skein/main.go imports " + strings.Join(named, ", ") + ": wire each adapter from a wire_<adapter>.go of its own"}
		}
	case !isWire:
		return []string{"cmd/skein/" + name + " is neither main.go nor a wire_<adapter>.go"}
	case len(wired) != 1 || path.Base(wired[0]) != want:
		return []string{"cmd/skein/" + name + " wires " + strings.Join(append([]string{}, wired...), ", ") + ": one adapter per file, the " + want + " it is named for"}
	}
	return nil
}

// The wiring rule, against planted files.
func TestTheWiringRuleFindsWhatIsWiredWhere(t *testing.T) {
	const m = "example.com/skein"
	src := func(imports ...string) []byte {
		var b strings.Builder
		b.WriteString("package main\n\nimport (\n")
		for _, i := range imports {
			b.WriteString("\t\"" + i + "\"\n")
		}
		b.WriteString(")\n")
		return []byte(b.String())
	}
	for _, c := range []struct {
		name    string
		src     []byte
		faulted bool
	}{
		{"main.go", src("os", m+"/internal/surfaces/cli/root"), false},
		{"main.go", src("os", m+"/internal/adapters/git"), true},
		{"wire_git.go", src(m+"/internal/adapters/git", m+"/internal/cli/cmd"), false},
		{"wire_git.go", src(m+"/internal/adapters/git", m+"/internal/adapters/gitread"), true},
		{"wire_git.go", src(m + "/internal/adapters/gitread"), true},
		{"wire_claude.go", src(m+"/internal/adapters/runtime/claude", m+"/internal/cli/cmd"), false},
		{"wire_inbox.go", src(m + "/internal/facts/inbox"), false},
		{"wire_inbox.go", src(m + "/internal/facts/spool"), true},
		{"main.go", src("os", m+"/internal/facts/inbox"), true},
		{"wire_launcher.go", src(m+"/internal/launcher", m+"/internal/cli/cmd"), false},
		{"wire_remote.go", src(m+"/internal/adapters/remote", m+"/internal/launcher", m+"/internal/machine"), false},
		{"setup.go", src("os"), true},
	} {
		if got := wiringFaults(m, c.name, c.src); (len(got) > 0) != c.faulted || slices.ContainsFunc(got, func(f string) bool { return !strings.Contains(f, c.name) }) {
			t.Errorf("%s %s: %v", c.name, c.src, got)
		}
	}
}

// rootDir is the command tree, whose tests wire what cmd/skein wires.
var rootDir = filepath.Join("..", "..", "surfaces", "cli", "root")

// cli/root's tests wire each adapter the command tree needs from a
// test file of its own, as cmd/skein wires the binary: main_test.go's
// TestMain sets only the environment and imports no adapter, and each
// wire_<name>_test.go wires its namesake, the launchers' file the launchers
// alone (tmux and Superset, which cmd/skein wires one per file).
//
// What it costs when this fails: every ticket that wires an adapter the
// command tree's tests need edits main_test.go's one import block and its
// one TestMain, and any two in one train conflict there.
func TestTheRootTestsWireEachAdapterInItsOwnFile(t *testing.T) {
	module, _ := goImports(t)
	files, err := filepath.Glob(filepath.Join(rootDir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	wires := 0
	for _, f := range files {
		name := filepath.Base(f)
		if name != "main_test.go" && !strings.HasPrefix(name, "wire_") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // the module's own source
		if err != nil {
			t.Fatal(err)
		}
		for _, fault := range rootWiringFaults(module, name, src) {
			t.Error(fault)
		}
		if name != "main_test.go" {
			wires++
		}
	}
	if wires == 0 {
		t.Fatal("cli/root holds no wire_<adapter>_test.go, so this checked nothing")
	}
}

// rootWiringFaults is what is wrong with name, main_test.go or one
// wire_<name>_test.go of cli/root.
func rootWiringFaults(module, name string, src []byte) []string {
	f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ImportsOnly)
	if err != nil {
		return []string{err.Error()}
	}
	want, _ := strings.CutSuffix(strings.TrimPrefix(name, "wire_"), "_test.go")
	var named, wrong []string
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value) //nolint:errcheck // a parsed import's path is quoted
		rel, ours := strings.CutPrefix(p, module+"/")
		if !ours {
			continue
		}
		if pl, ok, _ := placeOf(rel, legacy); !ok || pl.layer != adapters {
			continue
		}
		named = append(named, rel)
		launcher := strings.HasPrefix(rel, "internal/adapters/launcher/")
		if (want == "launchers") != launcher || (want != "launchers" && path.Base(rel) != want) {
			wrong = append(wrong, rel)
		}
	}
	switch {
	case name == "main_test.go":
		if len(named) > 0 {
			return []string{"internal/surfaces/cli/root/main_test.go imports " + strings.Join(named, ", ") + ": wire each adapter from a wire_<adapter>_test.go of its own"}
		}
	case len(named) == 0 || len(wrong) > 0:
		return []string{"internal/surfaces/cli/root/" + name + " wires " + strings.Join(named, ", ") + ": the " + want + " it is named for, and nothing else"}
	}
	return nil
}

// The root tests' wiring rule, against planted files.
func TestTheRootWiringRuleFindsWhatIsWiredWhere(t *testing.T) {
	const m = "example.com/skein"
	src := func(imports ...string) []byte {
		var b strings.Builder
		b.WriteString("package root\n\nimport (\n")
		for _, i := range imports {
			b.WriteString("\t\"" + i + "\"\n")
		}
		b.WriteString(")\n")
		return []byte(b.String())
	}
	for _, c := range []struct {
		name    string
		src     []byte
		faulted bool
	}{
		{"main_test.go", src("os", m+"/internal/tooling/clitest"), false},
		{"main_test.go", src("os", m+"/internal/adapters/gitread"), true},
		{"wire_gitread_test.go", src(m+"/internal/adapters/gitread", m+"/internal/cli/cmd"), false},
		{"wire_gitread_test.go", src(m+"/internal/adapters/gitread", m+"/internal/adapters/git"), true},
		{"wire_launchers_test.go", src(m+"/internal/adapters/launcher/tmux", m+"/internal/adapters/launcher/superset", m+"/internal/kernel/spec"), false},
		{"wire_launchers_test.go", src(m+"/internal/adapters/launcher/tmux", m+"/internal/adapters/gitread"), true},
		{"wire_launchd_test.go", src(m + "/internal/cli/cmd"), true},
	} {
		if got := rootWiringFaults(m, c.name, c.src); (len(got) > 0) != c.faulted || slices.ContainsFunc(got, func(f string) bool { return !strings.Contains(f, c.name) }) {
			t.Errorf("%s %s: %v", c.name, c.src, got)
		}
	}
}
