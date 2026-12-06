package repo

// Hard rule 3 (7.7, ruling 19): skein reaches the network only through an
// adapter. os/exec and database/sql have their guards (oneinterface_test.go,
// onestore_test.go); this one holds the network. No dial, listener or HTTP
// client is made outside internal/adapters, except a use
// testdata/net-allowed.txt names with its reason: the view's loopback
// listener and its probe, and a baseline that only shrinks.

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

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 3, Name: "the network only through an adapter", Holds: rule03Holds, Planted: rule03Planted})
}

// netFuncs are the names that connect, listen or serve wherever they are
// named, by their package's import path.
var netFuncs = map[string][]string{
	"net": {"Dial", "DialTimeout", "DialTCP", "DialUDP", "DialIP", "DialUnix", "Listen", "ListenTCP", "ListenUDP",
		"ListenIP", "ListenUnix", "ListenUnixgram", "ListenPacket", "ListenMulticastUDP", "FileConn", "FileListener"},
	"net/http": {"Get", "Head", "Post", "PostForm", "DefaultClient", "DefaultTransport", "ListenAndServe", "ListenAndServeTLS", "Serve", "ServeTLS"},
}

// netTypes are the types that connect, listen or serve once a value of one
// is made: a literal, new, or a var of the type. Naming one as a parameter
// or a field's type makes nothing, so a package may take a client it is
// handed.
var netTypes = map[string][]string{
	"net":      {"Dialer", "ListenConfig"},
	"net/http": {"Client", "Transport", "Server"},
}

// netMethods are the methods that listen whatever their receiver: a server
// made elsewhere still listens where this is called.
var netMethods = []string{"ListenAndServe", "ListenAndServeTLS"}

// A netUse is one place a file makes a network call: its file, its line and
// the name it made, as net-allowed.txt names it (http.Client, net.Dial,
// ListenAndServe).
type netUse struct {
	File string
	Line int
	Name string
}

// netUses are the network calls in one Go file, in the order they appear.
func netUses(rel string, src []byte) ([]netUse, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	nf := netImports(f)
	var out []netUse
	ast.Inspect(f, func(n ast.Node) bool {
		if at, name, ok := nf.use(n); ok {
			out = append(out, netUse{rel, fset.Position(at).Line, name})
		}
		return true
	})
	return out, nil
}

// netFile is the name a file gives each import of net or net/http, to its
// path.
type netFile map[string]string

func netImports(f *ast.File) netFile {
	names := netFile{}
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		if _, ok := netFuncs[p]; !ok {
			continue
		}
		n := filepath.Base(p)
		if im.Name != nil {
			n = im.Name.Name
		}
		names[n] = p
	}
	return names
}

// use is where n makes a network call and the name it makes, and false
// when it makes none.
func (nf netFile) use(n ast.Node) (token.Pos, string, bool) {
	switch n := n.(type) {
	case *ast.SelectorExpr:
		if name, ok := nf.named(n, netFuncs); ok {
			return n.Pos(), name, true
		}
		if id, ok := n.X.(*ast.Ident); slices.Contains(netMethods, n.Sel.Name) && (!ok || nf[id.Name] == "") {
			return n.Sel.Pos(), n.Sel.Name, true
		}
	case *ast.CompositeLit:
		if name, ok := nf.named(n.Type, netTypes); ok {
			return n.Pos(), name, true
		}
	case *ast.CallExpr:
		if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "new" && len(n.Args) == 1 {
			if name, ok := nf.named(n.Args[0], netTypes); ok {
				return n.Pos(), name, true
			}
		}
	case *ast.ValueSpec:
		if name, ok := nf.named(n.Type, netTypes); ok && len(n.Values) == 0 {
			return n.Pos(), name, true
		}
	}
	return token.NoPos, "", false
}

// named is e as pkg.Name when it names one of in's names of an import of
// the file, through a pointer or not.
func (nf netFile) named(e ast.Expr, in map[string][]string) (string, bool) {
	if u, ok := e.(*ast.StarExpr); ok {
		e = u.X
	}
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}
	p, ok := nf[id.Name]
	if !ok || !slices.Contains(in[p], sel.Sel.Name) {
		return "", false
	}
	return filepath.Base(p) + "." + sel.Sel.Name, true
}

// A netAllow is one line of net-allowed.txt.
type netAllow struct {
	File, Name, Why string
}

// readNetAllowed is net-allowed.txt's lines, and a fault for each line with
// no reason.
func readNetAllowed(text string) ([]netAllow, []string) {
	var out []netAllow
	var faults []string
	for i, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.SplitN(l, " ", 3)
		if len(f) < 3 || strings.TrimSpace(f[2]) == "" {
			faults = append(faults, fmt.Sprintf("net-allowed.txt:%d: %q has no reason: a use is allowed only with one", i+1, l))
			continue
		}
		out = append(out, netAllow{f[0], f[1], strings.TrimSpace(f[2])})
	}
	return out, faults
}

// underAdapters is a file of internal/adapters, where the network is
// reached.
func underAdapters(rel string) bool { return strings.HasPrefix(rel, "internal/adapters/") }

// netFaults is what files, path to Go source, break of rule 3 against
// allowed: each use outside internal/adapters that no line allows, each
// line whose file makes no such use (the list only shrinks), each line
// under internal/adapters, which needs none, and each file that can't be
// read (R9).
func netFaults(files map[string][]byte, allowed []netAllow) []string {
	var out []string
	used := map[netAllow]bool{}
	for _, rel := range slices.Sorted(func(yield func(string) bool) {
		for r := range files {
			if !yield(r) {
				return
			}
		}
	}) {
		uses, err := netUses(rel, files[rel])
		if err != nil {
			out = append(out, fmt.Sprintf("%s can't be read, so its network calls are unread: %v", rel, err))
			continue
		}
		for _, u := range uses {
			if underAdapters(u.File) {
				continue
			}
			i := slices.IndexFunc(allowed, func(a netAllow) bool { return a.File == u.File && a.Name == u.Name })
			if i < 0 {
				out = append(out, fmt.Sprintf("%s:%d: %s reaches the network outside internal/adapters, and testdata/net-allowed.txt does not allow it there (7.7 rule 3)", u.File, u.Line, u.Name))
				continue
			}
			used[netAllow{allowed[i].File, allowed[i].Name, ""}] = true
		}
	}
	for _, a := range allowed {
		switch {
		case underAdapters(a.File):
			out = append(out, fmt.Sprintf("net-allowed.txt allows %s in %s, under internal/adapters, which needs no line: take it out", a.Name, a.File))
		case !used[netAllow{a.File, a.Name, ""}]:
			out = append(out, fmt.Sprintf("net-allowed.txt allows %s in %s, which makes none: take the line out, the list only shrinks", a.Name, a.File))
		}
	}
	return out
}

// rule03Holds is netFaults over every non-test Go file of the tree and the
// allowlist as committed.
func rule03Holds(t *testing.T) []string {
	files := map[string][]byte{}
	for rel, f := range repoTree(t) {
		if goSource(rel) {
			files[rel] = f.Data
		}
	}
	b, err := os.ReadFile(filepath.Join("testdata", "net-allowed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	allowed, faults := readNetAllowed(string(b))
	if len(allowed) == 0 {
		t.Fatal("net-allowed.txt allows nothing, so the view's own listener would be read as a fault: the file was not read as this test thinks")
	}
	return append(faults, netFaults(files, allowed)...)
}

// rule03Planted is netFaults over an application package that fetches a
// page itself.
func rule03Planted(*testing.T) []string {
	return netFaults(map[string][]byte{
		"internal/app/query/query.go": []byte("package query\n\nimport \"net/http\"\n\nfunc Fetch() { _, _ = http.Get(\"http://example.com\") }\n"),
	}, nil)
}

// What it costs when this fails: a command or a reader opens a connection
// or a port itself, and the one adapter a test can fake, and the view's one
// loopback listener, are no longer the only ways skein reaches the network.
func TestRule03Network(t *testing.T) {
	for _, f := range rule03Holds(t) {
		t.Error(f)
	}
	if got := rule03Planted(t); len(got) != 1 || !strings.Contains(got[0], "internal/app/query/query.go:5: http.Get") {
		t.Errorf("the planted http.Get in internal/app/query reads as %q", got)
	}
	src := func(body string) []byte {
		return []byte("package p\n\nimport (\n\t\"net\"\n\tweb \"net/http\"\n)\n\n" + body + "\n")
	}
	allow := []netAllow{{"internal/view/v.go", "http.Server", "the view"}, {"internal/view/v.go", "ListenAndServe", "the view"}}
	for _, c := range []struct {
		name  string
		files map[string][]byte
		allow []netAllow
		want  []string
	}{
		{"a dial outside the adapters", map[string][]byte{"internal/app/watch/w.go": src("func f() { _, _ = net.Dial(\"tcp\", \"box:1\"); var _ web.Handler }")}, nil,
			[]string{"internal/app/watch/w.go:8: net.Dial reaches the network"}},
		{"a client by an import's own name", map[string][]byte{"internal/cli/c.go": src("var _ net.Addr\nvar c = &web.Client{}")}, nil,
			[]string{"internal/cli/c.go:9: http.Client reaches the network"}},
		{"a zero dialer and a new transport", map[string][]byte{"internal/cli/c.go": src("var d net.Dialer\nvar t = new(web.Transport)\nvar _ = web.Get")}, nil,
			[]string{"internal/cli/c.go:8: net.Dialer", "internal/cli/c.go:9: http.Transport", "internal/cli/c.go:10: http.Get"}},
		{"a client handed in is no client made", map[string][]byte{"internal/notify/n.go": src("type T struct{ C *web.Client }\nfunc f(c *web.Client, _ net.Conn) { _, _ = c.Do(nil) }")}, nil, nil},
		{"the adapters may", map[string][]byte{"internal/adapters/remote/r.go": src("var c = web.Client{}\nvar _, _ = net.Listen(\"unix\", \"x\")")}, nil, nil},
		{"an allowed server and its listener", map[string][]byte{"internal/view/v.go": src("var _ net.Addr\nfunc f() { s := &web.Server{}; _ = s.ListenAndServe() }")}, allow, nil},
		{"an allowed file's other call", map[string][]byte{"internal/view/v.go": src("func f() { s := &web.Server{}; _ = s.ListenAndServe(); _, _ = net.Dial(\"tcp\", \"x\") }")}, allow,
			[]string{"internal/view/v.go:8: net.Dial reaches the network"}},
		{"a line its file no longer needs", map[string][]byte{"internal/view/v.go": src("func f() { s := &web.Server{}; _ = s.Shutdown(nil) }\nvar _ net.Addr")}, allow,
			[]string{"allows ListenAndServe in internal/view/v.go, which makes none"}},
		{"a line under the adapters", nil, []netAllow{{"internal/adapters/remote/r.go", "http.Client", "why"}},
			[]string{"under internal/adapters, which needs no line"}},
	} {
		got := netFaults(c.files, c.allow)
		if len(got) != len(c.want) {
			t.Errorf("%s: got %q, want %d faults like %q", c.name, got, len(c.want), c.want)
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s: fault %d is %q, want it to say %q", c.name, i, got[i], w)
			}
		}
	}
	if _, faults := readNetAllowed("internal/view/view.go http.Server\n"); len(faults) != 1 {
		t.Errorf("a line with no reason reads as %q, want one fault", faults)
	}
}
