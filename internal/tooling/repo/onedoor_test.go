package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The Engine is the one door on a machine: no command a person runs serves
// anything from its own process. Every call that listens or serves, read
// in every file of the program (internal/tooling, which only tests use, is
// not), is in the place that serves for the Engine:
//   - the Engine's socket: door.Open, in the Engine's process, which only
//     skein-engine imports;
//   - Skein Web: view.Serve in serveWeb, which only engine web (the
//     Engine's child) calls, and skein view on a socket launchd hands it,
//     from the unit setup installed before the Engine served the page and
//     now removes;
//   - go-socket's listen, called only by the packages that wrap it.
//
// The approvals socket listens for no caller of the program.
//
// What it costs when this fails: a command starts serving in its own process
// beside the Engine, a second door with its own idea of who may call, and
// two processes contend for one address.
func TestOnlyTheEngineServes(t *testing.T) {
	t.Parallel()
	var bad []string
	const engine = "github.com/birdtable/skein/internal/engine/host/process"
	for _, rel := range filesIn(t, goSource) {
		if strings.HasPrefix(rel, "internal/tooling/") { // what only tests use, outside the program: a helper may find a free port
			continue
		}
		src := repoTree(t)[rel].Data
		bad = append(bad, servesOutsideTheEngine(t, rel, src)...)
		f, err := parser.ParseFile(token.NewFileSet(), rel, src, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		if slices.Contains(slices.Collect(maps.Values(importNames(f))), engine) && path.Dir(rel) != "cmd/skein-engine" {
			bad = append(bad, rel+" imports the Engine's process, which skein-engine alone runs")
		}
	}
	if len(bad) > 0 {
		t.Errorf("these serve outside the Engine's door and Skein Web, though no command serves from its own process: serve through the Engine instead:\n  %s", strings.Join(bad, "\n  "))
	}
	planted := map[string]string{
		"internal/cli/cmd/status.go":     "package cmd\nimport \"github.com/birdtable/skein/internal/view\"\nfunc Status() { view.Serve(ctx, a, nil, h) }\n",
		"internal/cli/cmd/fleetup.go":    "package cmd\nfunc Up() { serveWeb(ctx, d, v, at, nil) }\n",
		"internal/cli/cmd/watch.go":      "package cmd\nimport \"github.com/birdtable/skein/internal/engine/host/door\"\nfunc Watch() { door.Open(ctx, f, k) }\n",
		"internal/plan/approve.go":       "package plan\nimport \"github.com/birdtable/skein/internal/surfaces/api/socket\"\nfunc f() { socket.Listen(ctx, c) }\n",
		"internal/report/serve.go":       "package report\nimport gl \"github.com/birdtable/go-socket/listen\"\nfunc f() { gl.Listen(s, a) }\n",
		"internal/cli/cmd/engineweb.go":  "package cmd\nfunc EngineWeb() { serveWeb(ctx, d, v, at, nil) }\n",
		"internal/engine/host/process/p": "package process\nimport \"github.com/birdtable/skein/internal/engine/host/door\"\nfunc Run() { door.Open(ctx, f, k) }\n",
	}
	for rel, src := range planted {
		found := len(servesOutsideTheEngine(t, rel, []byte(src))) > 0
		if want := !strings.HasSuffix(rel, "engineweb.go") && !strings.HasSuffix(rel, "/p"); found != want {
			t.Errorf("the scan reads %s as serving outside the Engine: %v, want %v", rel, found, want)
		}
	}
}

// serving is each call that listens or serves, by its package's import path
// and name, and the places allowed to make it: a folder, or a folder's file
// and the function the call is in ("internal/cli/cmd/view.go View"). A
// package's own folder alone is no caller outside it.
func serving() map[string][]string {
	return map[string][]string{
		goSocketListen + ".Listen":                                       {"internal/view", "internal/engine/host/door", "internal/surfaces/api/socket"},
		goSocketListen + ".Serve":                                        {"internal/view", "internal/engine/host/door", "internal/surfaces/api/socket"},
		goSocketListen + ".Activated":                                    {"internal/view"},
		"github.com/birdtable/skein/internal/view.Serve":                 {"internal/cli/cmd/view.go serveWeb"},
		"github.com/birdtable/skein/internal/view.Listen":                {"internal/view"},
		"github.com/birdtable/skein/internal/view.Activated":             {"internal/cli/cmd/view.go View"},
		"github.com/birdtable/skein/internal/engine/host/door.Open":      {"internal/engine/host/process"},
		"github.com/birdtable/skein/internal/surfaces/api/socket.Listen": {"internal/surfaces/api/socket"},
		// serveWeb is package cmd's own, so it is called by its bare name
		"github.com/birdtable/skein/internal/cli/cmd.serveWeb": {"internal/cli/cmd/engineweb.go EngineWeb", "internal/cli/cmd/view.go View"},
	}
}

// servesOutsideTheEngine is each call in src, the file rel, that serving
// holds and that is not in one of its places, as rel:line.
func servesOutsideTheEngine(t *testing.T, rel string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	names := importNames(f)
	own := "github.com/birdtable/skein/" + path.Dir(rel)
	calls := serving()
	var bad []string
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			key := ""
			switch c := call.Fun.(type) {
			case *ast.SelectorExpr:
				if x, ok := c.X.(*ast.Ident); ok && names[x.Name] != "" {
					key = names[x.Name] + "." + c.Sel.Name
				}
			case *ast.Ident:
				key = own + "." + c.Name
			}
			places, held := calls[key]
			if held && !slices.ContainsFunc(places, func(p string) bool { return p == path.Dir(rel) || p == rel+" "+fn.Name.Name }) {
				bad = append(bad, rel+":"+strconv.Itoa(fset.Position(call.Pos()).Line)+" "+fn.Name.Name+" calls "+key)
			}
			return true
		})
	}
	return bad
}
