package repo

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// plainCommands are the programs that link no C code: the client's, skein
// and skein-plain, the build that holds the vendor out of the core, the hook
// program, and the Engine, skein-engine. skein-database alone links it.
func plainCommands() []string {
	return []string{"cmd/skein", "cmd/skein-plain", "cmd/skein-hook", "cmd/skein-engine"}
}

// cgoFaults is each package of module, under dir, that one of starts
// reaches through the module's own imports and whose Go files import "C",
// each named with the chain that reaches it. It reads every non-test Go file
// of each package with go/parser, imports only, whatever its build tags, so
// a file built on one system alone counts. It builds nothing and runs no
// program.
func cgoFaults(dir, module string, starts []string) ([]string, error) {
	from := map[string]string{}
	queue := []string{}
	for _, s := range starts {
		from[s], queue = "", append(queue, s)
	}
	var out []string
	for len(queue) > 0 {
		pkg := queue[0]
		queue = queue[1:]
		files, err := filepath.Glob(filepath.Join(dir, filepath.FromSlash(pkg), "*.go"))
		if err != nil {
			return nil, err
		}
		cgo := ""
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			ast, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
			if err != nil {
				return nil, err
			}
			for _, spec := range ast.Imports {
				path, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return nil, err
				}
				if path == "C" && cgo == "" {
					cgo = filepath.Base(f)
				}
				rel, ok := strings.CutPrefix(path, module+"/")
				if _, seen := from[rel]; ok && !seen {
					from[rel], queue = pkg, append(queue, rel)
				}
			}
		}
		if cgo != "" {
			chain := []string{pkg}
			for at := from[pkg]; at != ""; at = from[at] {
				chain = append([]string{at}, chain...)
			}
			out = append(out, pkg+"/"+cgo+` imports "C", and a program built without it links it, by `+strings.Join(chain, " -> ")+
				": the client and the Engine are each one static binary with no C code; C belongs to skein-database alone")
		}
	}
	slices.Sort(out)
	return out, nil
}

// hookGate is Taskfile.yml's hook-gate task, from its name to the next
// task's.
func hookGate(t *testing.T) string {
	t.Helper()
	_, rest, ok := strings.Cut(readRepoFile(t, "Taskfile.yml"), "\n  hook-gate:\n")
	if !ok {
		t.Fatal("Taskfile.yml has no hook-gate task")
	}
	body, _, _ := strings.Cut(rest, "\n\n")
	return body
}

// The client and the Engine build with no C code, and the gate holds it twice.
// The hook-gate member's recipe, read as text, lists the C files of every
// package cmd/skein, cmd/skein-plain, cmd/skein-hook and cmd/skein-engine link
// with cgo on, builds the client's with CGO_ENABLED=0 and reads that back from
// each binary with go version -m, and times the small hook program, cmd/skein-hook.
// And no package of the module that they reach imports "C", read
// with go/parser: a planted one is named with the chain that links it, and
// one only skein-database reaches is not.
//
// What it costs when this fails: the client or the Engine grows a C dependency, its
// release builds need a C toolchain on every system, and a binary that
// was one file to copy needs a library beside it.
func TestTheBuildIsStaticAndPlainBuilds(t *testing.T) {
	t.Parallel()
	gate := hookGate(t)
	for _, want := range []string{
		"go list -deps", ".CgoFiles", "' ./cmd/skein ./cmd/skein-plain ./cmd/skein-hook ./cmd/skein-engine) &&",
		"CGO_ENABLED=0 go build -trimpath -ldflags \"-s -w\" -o {{.OUT}}/hook-gate{{exeExt}} ./cmd/skein &&",
		"v=$(go version -m {{.OUT}}/hook-gate{{exeExt}}) &&",
		`case "$v" in *CGO_ENABLED=0*) ;;`,
		"CGO_ENABLED=0 go build -trimpath -o {{.OUT}}/skein-plain{{exeExt}} ./cmd/skein-plain &&",
		"p=$(go version -m {{.OUT}}/skein-plain{{exeExt}}) &&",
		`case "$p" in *CGO_ENABLED=0*) ;;`,
		"CGO_ENABLED=0 go build -trimpath -ldflags \"-s -w\" -o {{.OUT}}/skein-hook{{exeExt}} ./cmd/skein-hook &&",
		"h=$(go version -m {{.OUT}}/skein-hook{{exeExt}}) &&",
		`case "$h" in *CGO_ENABLED=0*) ;;`,
		"hookbench -bin {{.OUT}}/skein-hook{{exeExt}}",
	} {
		if !strings.Contains(gate, want) {
			t.Errorf("Taskfile.yml's hook-gate lacks %q", want)
		}
	}

	module := modulePathOf(t, readRepoFile(t, "go.mod"))
	faults, err := cgoFaults(root(t), module, plainCommands())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range faults {
		t.Error(f)
	}

	planted := isolate.TempDir(t)
	for file, src := range map[string]string{
		"cmd/skein/main.go":             "package main\nimport _ \"example.com/acme/internal/kernel/clock\"\nfunc main() {}\n",
		"internal/kernel/clock/c.go":    "package clock\n// #include <stdlib.h>\nimport \"C\"\n",
		"internal/kernel/clock/go.go":   "package clock\nimport \"fmt\"\nvar _ = fmt.Sprint\n",
		"internal/database/store/db.go": "package store\nimport \"C\"\n",
		"cmd/skein-database/main.go":    "package main\nimport _ \"example.com/acme/internal/database/store\"\nfunc main() {}\n",
	} {
		p := filepath.Join(planted, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := cgoFaults(planted, "example.com/acme", []string{"cmd/skein"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0], `internal/kernel/clock/c.go imports "C", and a program built without it links it, by cmd/skein -> internal/kernel/clock`) {
		t.Errorf("a planted import \"C\" the client reaches, and one only skein-database reaches, were read as %q, want the client's alone, named", got)
	}
}

// modulePathOf is the module line of a go.mod.
func modulePathOf(t *testing.T, gomod string) string {
	t.Helper()
	for line := range strings.Lines(gomod) {
		if m, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.TrimSpace(m)
		}
	}
	t.Fatal("go.mod names no module")
	return ""
}
