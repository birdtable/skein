package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// skein dials a local socket through go-socket's dial, which on Windows opens the named pipe the
// listener made and on Unix dials the socket as net does. A net dial of "unix" in skein's own
// code has no Windows answer.
//
// What it costs when this fails: a client of the Engine's socket works on macOS and Linux and
// finds no listener on Windows.
func TestNoUnixDialBeyondGoSocket(t *testing.T) {
	t.Parallel()
	var bad []string
	for _, rel := range filesIn(t, goSourceAndTests) {
		bad = append(bad, unixDialsIn(t, rel, repoTree(t)[rel].Data)...)
	}
	if len(bad) > 0 {
		t.Errorf("these dial a Unix socket through net: dial through go-socket's dial (dial.Local, or dial.Client for an http.Client):\n  %s", strings.Join(bad, "\n  "))
	}
	srcs := map[string]string{
		"join.go":     "package x\nimport \"net\"\nfunc f() { _ = net.JoinHostPort }\n",
		"dialer.go":   "package x\nimport (\"context\"; \"net\")\nfunc f(ctx context.Context) { _, _ = (&net.Dialer{}).DialContext(ctx, \"unix\", \"/s\") }\n",
		"netdial.go":  "package x\nimport \"net\"\nfunc f() { _, _ = net.Dial(\"unix\", \"/s\") }\n",
		"timeout.go":  "package x\nimport \"net\"\nfunc f() { _, _ = net.DialTimeout(\"unixpacket\", \"/s\", 0) }\n",
		"dialunix.go": "package x\nimport \"net\"\nfunc f() { _, _ = net.DialUnix(\"unix\", nil, nil) }\n",
		"tcp.go":      "package x\nimport \"net\"\nfunc f() { _, _ = net.Dial(\"tcp\", \"box:1\") }\n",
		"gosocket.go": "package x\nimport \"github.com/birdtable/go-socket/dial\"\nfunc f() { _, _ = dial.Local(ctx, \"/s\") }\n",
	}
	for name, src := range srcs {
		want := name != "join.go" && name != "tcp.go" && name != "gosocket.go"
		if found := len(unixDialsIn(t, name, []byte(src))) > 0; found != want {
			t.Errorf("the scan reads %s as a Unix dial: %v, want %v", name, found, want)
		}
	}
}

// unixDialsIn is each place in src, the file rel, that dials a Unix socket through net, as
// rel:line: net.DialUnix, and a Dial, DialTimeout or DialContext whose network is "unix",
// "unixpacket" or "unixgram".
func unixDialsIn(t *testing.T, rel string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	names := importNames(f)
	var bad []string
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		s, ok := c.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		at := rel + ":" + strconv.Itoa(fset.Position(c.Pos()).Line)
		if names[identName(s.X)] == "net" && s.Sel.Name == "DialUnix" {
			bad = append(bad, at+": net.DialUnix")
			return true
		}
		if s.Sel.Name != "Dial" && s.Sel.Name != "DialTimeout" && s.Sel.Name != "DialContext" {
			return true
		}
		for _, a := range c.Args {
			if l, ok := a.(*ast.BasicLit); ok && l.Kind == token.STRING {
				if v, err := strconv.Unquote(l.Value); err == nil && strings.HasPrefix(v, "unix") {
					bad = append(bad, at+": "+s.Sel.Name+" of "+l.Value)
				}
				break
			}
		}
		return true
	})
	return bad
}

// goSourceAndTests is goSource with the tests: a test that dials the socket the way a program
// does is held to the same dial.
func goSourceAndTests(rel string) bool {
	return strings.HasSuffix(rel, ".go") && goSource(strings.TrimSuffix(rel, "_test.go")+".go")
}
