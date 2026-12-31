package repo

import (
	"bytes"
	"go/ast"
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

// What skein listens on. The view binds loopback alone, through
// go-socket's listen with LoopbackOnly, and the approvals socket is a Unix
// socket in the owner's state folder, a path listen.Local names; nothing of
// skein binds a TCP address any other way, through net or net/http.
//
// What it costs when this fails: the default binary answers the Write and
// Approvals calls, or the view, on an address another machine reaches.
func TestNoListenerBeyondLoopback(t *testing.T) {
	t.Parallel()
	var bad []string
	for _, rel := range filesIn(t, goSource) {
		bad = append(bad, listenersIn(t, rel, repoTree(t)[rel].Data)...)
	}
	if len(bad) > 0 {
		t.Errorf("these bind a listener that is neither loopback nor the approvals socket: bind through go-socket's listen with LoopbackOnly, or at a path listen.Local names:\n  %s", strings.Join(bad, "\n  "))
	}
	held := map[string]string{
		"tcp.go":      "package x\nimport \"net\"\nfunc f() { net.Listen(\"tcp\", \":0\") }\n",
		"http.go":     "package x\nimport \"net/http\"\nfunc f() { http.ListenAndServe(\":0\", nil) }\n",
		"all.go":      "package x\nimport \"github.com/birdtable/go-socket/listen\"\nfunc f() { a, _ := listen.Local(d, n); listen.Listen(ctx, \":0\", listen.SocketMode(0o660)); _ = a }\n",
		"loopback.go": "package x\nimport \"github.com/birdtable/go-socket/listen\"\nfunc f() { listen.Listen(ctx, a, listen.LoopbackOnly()) }\n",
		"socket.go":   "package x\nimport \"github.com/birdtable/go-socket/listen\"\nfunc f() { a, _ := listen.Local(d, n); listen.Listen(ctx, a, listen.SocketMode(0o660)) }\n",
	}
	for name, src := range held {
		found := len(listenersIn(t, name, []byte(src))) > 0
		if want := name != "loopback.go" && name != "socket.go"; found != want {
			t.Errorf("the scan reads %s as binding beyond loopback: %v, want %v", name, found, want)
		}
	}
}

// listenersIn is each place in src, the file rel, that binds a listener
// neither loopback nor at a path listen.Local names, as rel:line.
func listenersIn(t *testing.T, rel string, src []byte) []string {
	t.Helper()
	// net's calls that bind a listener of their own
	netListens := []string{"Listen", "ListenTCP", "ListenUDP", "ListenUnix", "ListenUnixgram", "ListenIP", "ListenPacket", "ListenMulticastUDP"}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	names := importNames(f)
	at := func(n ast.Node) string { return rel + ":" + strconv.Itoa(fset.Position(n.Pos()).Line) }
	var bad []string
	for _, d := range f.Decls {
		local := localAddrs(d, names)
		ast.Inspect(d, func(n ast.Node) bool {
			if lit, ok := n.(*ast.CompositeLit); ok {
				if s, ok := lit.Type.(*ast.SelectorExpr); ok && names[identName(s.X)] == "net" && s.Sel.Name == "ListenConfig" {
					bad = append(bad, at(n)+": net.ListenConfig")
				}
			}
			if s, ok := n.(*ast.SelectorExpr); ok && (s.Sel.Name == "ListenAndServe" || s.Sel.Name == "ListenAndServeTLS") {
				bad = append(bad, at(n)+": "+s.Sel.Name)
			}
			pkg, fn, ok := pkgCall(n, names)
			switch {
			case !ok:
			case pkg == "net" && slices.Contains(netListens, fn):
				bad = append(bad, at(n)+": net."+fn)
			case pkg == goSocketListen && fn == "Listen" && !hasOption(n.(*ast.CallExpr), names, "LoopbackOnly") && !atLocal(n.(*ast.CallExpr), local):
				bad = append(bad, at(n)+": listen.Listen with neither LoopbackOnly nor a path listen.Local names")
			}
			return true
		})
	}
	return bad
}

// localAddrs is the names d assigns a listen.Local address to.
func localAddrs(d ast.Decl, names map[string]string) map[string]bool {
	local := map[string]bool{}
	ast.Inspect(d, func(n ast.Node) bool {
		if a, ok := n.(*ast.AssignStmt); ok && len(a.Rhs) == 1 && len(a.Lhs) > 0 {
			if pkg, fn, ok := pkgCall(a.Rhs[0], names); ok && pkg == goSocketListen && fn == "Local" {
				local[identName(a.Lhs[0])] = true
			}
		}
		return true
	})
	return local
}

// atLocal is whether c, a call of listen.Listen, binds an address a
// listen.Local call gave: a socket's path, never a TCP address.
func atLocal(c *ast.CallExpr, local map[string]bool) bool {
	return len(c.Args) > 1 && local[identName(c.Args[1])]
}

const (
	goSocketListen = "github.com/birdtable/go-socket/listen"
	goSocketPeer   = "github.com/birdtable/go-socket/peer"
)

// importNames is each name f's imports are known by in it, to the import's path.
func importNames(f *ast.File) map[string]string {
	names := map[string]string{}
	for _, im := range f.Imports {
		p, err := strconv.Unquote(im.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(p)
		if im.Name != nil {
			name = im.Name.Name
		}
		names[name] = p
	}
	return names
}

// identName is e's name where it is a plain identifier.
func identName(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// pkgCall is the import path and function n calls, where n is a call of an
// imported package's function.
func pkgCall(n ast.Node, names map[string]string) (pkg, fn string, ok bool) {
	c, isCall := n.(*ast.CallExpr)
	if !isCall {
		return "", "", false
	}
	s, isSel := c.Fun.(*ast.SelectorExpr)
	if !isSel {
		return "", "", false
	}
	pkg, ok = names[identName(s.X)]
	return pkg, s.Sel.Name, ok
}

// hasOption is whether c passes go-socket listen's option opt among its arguments.
func hasOption(c *ast.CallExpr, names map[string]string, opt string) bool {
	return slices.ContainsFunc(c.Args, func(a ast.Expr) bool {
		pkg, fn, ok := pkgCall(a, names)
		return ok && pkg == goSocketListen && fn == opt
	})
}

// Go-socket's listen and peer are imported where each is held and
// nowhere else: listen by the view (loopback), the approvals socket,
// skein-engine's door, skein-database's socket and the suites' enginetest, which picks a free loopback
// port, and peer by osuser, which reads who called, by the
// door and skein-database's socket, which close another account's connection, by engineclient,
// which reads who answers the engine's socket, and by the approvals socket,
// whose listener where the address is a named pipe is peer.ListenPipe's,
// the one call that makes a pipe with its access list. No file of skein
// reads a peer's credentials itself.
//
// What it costs when this fails: a second socket or a second reading of
// who called grows beside the held one, with its own idea of who may call.
func TestGoSocketIsImportedWhereItIsHeld(t *testing.T) {
	t.Parallel()
	held := map[string][]string{
		goSocketListen: {"internal/surfaces/api/socket", "internal/database/process", "internal/engine/host/door", "internal/tooling/acceptance/enginetest"},
		goSocketPeer:   {"internal/adapters/identity/osuser", "internal/engine/host/door", "internal/adapters/engineclient", "internal/surfaces/api/socket", "internal/database/process"},
	}
	var bad []string
	for _, rel := range filesIn(t, goSource) {
		f, err := parser.ParseFile(token.NewFileSet(), rel, repoTree(t)[rel].Data, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		for _, p := range importNames(f) {
			if dirs, ok := held[p]; ok && !slices.Contains(dirs, path.Dir(rel)) {
				bad = append(bad, rel+" imports "+p)
			}
		}
	}
	if len(bad) > 0 {
		t.Errorf("go-socket is held by its own packages alone (%v):\n  %s", held, strings.Join(bad, "\n  "))
	}
	creds := [][]byte{[]byte("Getsockopt" + "Ucred"), []byte("Getsockopt" + "Xucred")}
	var reads []string
	for _, rel := range filesIn(t, func(rel string) bool { return strings.HasSuffix(rel, ".go") }) {
		if slices.ContainsFunc(creds, func(c []byte) bool { return bytes.Contains(repoTree(t)[rel].Data, c) }) {
			reads = append(reads, rel)
		}
	}
	if len(reads) > 0 {
		t.Errorf("these read a peer's credentials themselves: ask osuser's Peer, which asks go-socket's peer: %v", reads)
	}
}

// The units that run on every hook call, and the plain binaries
// once they are made, link no go-socket package and not the approvals
// socket, read for linux, darwin and windows; the small hook program,
// which proves the Engine's socket by its peer, links the peer reader and
// no listener. cmd/skein-plain is the whole
// command tree, whose view listens on loopback through go-socket's
// listen, so it is held to the peer reader and the approvals socket alone.
//
// What it costs when this fails: every hook call of every agent loads a
// listener and a peer reader it never uses.
func TestPlainLinksNoAdapter(t *testing.T) {
	t.Parallel()
	approvals := "github.com/birdtable/skein/internal/surfaces/api/socket"
	type group struct {
		units, banned []string
	}
	hook := group{units: []string{"./internal/hook", "./internal/app/hooks"}, banned: []string{goSocketListen, goSocketPeer, approvals}}
	groups := []group{hook}
	if _, err := os.Stat(filepath.Join(repoRoot, "cmd", "skein-hook")); err == nil {
		// The small hook program dials the Engine itself, and proves the
		// socket is skein-engine's by the peer's account and process
		// (engineclient's Proven), as skein's hook does through cmd/skein's
		// wiring: it links the peer reader, never a listener.
		groups = append(groups, group{units: []string{"./cmd/skein-hook"}, banned: []string{goSocketListen, approvals}})
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "cmd", "skein-plain")); err == nil {
		groups = append(groups, group{units: []string{"./cmd/skein-plain"}, banned: []string{goSocketPeer, approvals}})
	}
	for _, goos := range []string{"linux", "darwin", "windows"} {
		for _, g := range groups {
			args := append([]string{"list", "-deps", "-f", "{{.ImportPath}} {{join .Imports \" \"}}"}, g.units...)
			out, err := goCommandEnv(repoRoot, []string{"GOOS=" + goos, "CGO_ENABLED=0"}, args...)
			if err != nil {
				t.Fatalf("%s: %v", goos, err)
			}
			imports := map[string][]string{}
			for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
				if f := strings.Fields(line); len(f) > 0 {
					imports[f[0]] = f[1:]
				}
			}
			if _, ok := imports["github.com/birdtable/skein/internal/kernel/spec"]; !ok {
				t.Fatalf("%s: go list found no internal/kernel/spec under %v, so this checked nothing", goos, g.units)
			}
			for _, p := range g.banned {
				if _, ok := imports[p]; ok {
					t.Errorf("%s: %v link %s, through %s", goos, g.units, p, strings.Join(chainTo(imports, g.units, p), " -> "))
				}
			}
		}
	}
}

// repoRoot is the module's root, from this package's folder.
const repoRoot = "../../.."
