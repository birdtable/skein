package repo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
)

// wallClockHeld lists the tests that still compare a measured wall-clock time
// with a bar, as file:Test. The list only shrinks: a test that no longer
// offends comes off it, and one not on it that offends is red.
const wallClockHeld = "testdata/wallclock-held.txt"

// notTagRune is whether r cannot be in a build tag's name.
func notTagRune(r rune) bool {
	return r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9')
}

// perfTagged is whether a file's build constraint names the perf tag, the tier
// where a wall-clock bar belongs.
func perfTagged(src []byte) bool {
	for line := range strings.SplitSeq(string(src), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			return false
		}
		if rest, ok := strings.CutPrefix(line, "//go:build"); ok && slices.Contains(strings.FieldsFunc(rest, notTagRune), "perf") {
			return true
		}
	}
	return false
}

// clockScan follows, through one function, which locals hold time.Now() and
// which hold a wall-clock reading.
type clockScan struct {
	now, read map[string]bool
}

func (c *clockScan) isNow(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return c.isNow(e.X)
	case *ast.Ident:
		return c.now[e.Name]
	case *ast.CallExpr:
		return selector(e.Fun, "time", "Now")
	}
	return false
}

func (c *clockScan) isRead(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return c.isRead(e.X)
	case *ast.Ident:
		return c.read[e.Name]
	case *ast.BinaryExpr:
		return c.isRead(e.X) || c.isRead(e.Y)
	case *ast.CallExpr:
		return c.isReadCall(e)
	}
	return false
}

// isReadCall is a call that is a reading, or a method or conversion of one.
func (c *clockScan) isReadCall(e *ast.CallExpr) bool {
	if selector(e.Fun, "time", "Since") {
		return true
	}
	if s, ok := e.Fun.(*ast.SelectorExpr); ok {
		if s.Sel.Name == "Sub" && len(e.Args) == 1 && (c.isNow(s.X) || c.isNow(e.Args[0])) {
			return true
		}
		return c.isRead(s.X)
	}
	return len(e.Args) == 1 && c.isRead(e.Args[0])
}

// visit notes what a node assigns, and says whether it is a comparison of a
// reading with something that is not one.
func (c *clockScan) visit(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.AssignStmt:
		if len(n.Lhs) == len(n.Rhs) {
			for i, l := range n.Lhs {
				if id, ok := l.(*ast.Ident); ok {
					c.set(id.Name, n.Rhs[i])
				}
			}
		}
	case *ast.ValueSpec:
		if len(n.Names) == len(n.Values) {
			for i, id := range n.Names {
				c.set(id.Name, n.Values[i])
			}
		}
	case *ast.BinaryExpr:
		switch n.Op {
		case token.LSS, token.LEQ, token.GTR, token.GEQ:
			return c.isRead(n.X) != c.isRead(n.Y)
		}
	}
	return false
}

func (c *clockScan) set(name string, e ast.Expr) {
	c.now[name] = c.isNow(e)
	c.read[name] = c.isRead(e)
}

// wallClockOffenders are the top-level functions of the Go file src that
// compare (<, <=, >, >=) a wall-clock reading with something else: time.Since,
// or Sub of a time.Now (or a local set from one), or a local set from either,
// through a conversion or a method such as Seconds. A fake clock's Sub, an
// ordering of two timestamps and a select on time.After are no reading of the
// wall clock against a bar.
func wallClockOffenders(name string, src []byte) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		c := &clockScan{now: map[string]bool{}, read: map[string]bool{}}
		offends := false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if c.visit(n) {
				offends = true
			}
			return true
		})
		if offends {
			out = append(out, name+":"+fn.Name.Name)
		}
	}
	return out, nil
}

// selector is whether e is pkg.name.
func selector(e ast.Expr, pkg, name string) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != name {
		return false
	}
	id, ok := s.X.(*ast.Ident)
	return ok && id.Name == pkg
}

// Test: the scan flags a comparison of a measured wall-clock time with a bar,
// however it is spelled, and nothing a hang detector or a fake clock does.
//
// What it costs when this fails: either a test that fails on a busy machine
// goes in unseen, or a hang detector is refused and gets taken out.
func TestTheWallClockScanFlagsABarAndNothingElse(t *testing.T) {
	t.Parallel()
	const head = "package p\nimport (\"testing\";\"time\";\"context\")\nvar _ = context.Background\n"
	flagged := map[string]string{
		"since":     "start := time.Now()\nif time.Since(start) < time.Second { t.Fatal() }",
		"local":     "start := time.Now()\nel := time.Since(start)\nif el > 2*time.Second { t.Fatal() }",
		"sub":       "a := time.Now()\nb := time.Now()\nif b.Sub(a) >= time.Millisecond { t.Fatal() }",
		"ratio":     "s := time.Now()\nel := time.Since(s)\nif el.Seconds()/3 > 0.5 { t.Fatal() }",
		"converted": "s := time.Now()\nel := time.Since(s)\nif float64(el) <= 5e6 { t.Fatal() }",
	}
	for name, body := range flagged {
		got, err := wallClockOffenders("x_test.go", []byte(head+"func TestX(t *testing.T) {\n"+body+"\n}\n"))
		if err != nil || !slices.Equal(got, []string{"x_test.go:TestX"}) {
			t.Errorf("%s: flagged %v (%v), want TestX", name, got, err)
		}
	}
	clean := map[string]string{
		"hang":     "done := make(chan struct{})\nselect {\ncase <-done:\ncase <-time.After(time.Second):\nt.Fatal()\n}",
		"deadline": "ctx, cancel := context.WithTimeout(context.Background(), time.Second)\ndefer cancel()\n<-ctx.Done()",
		"fake":     "at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)\nlater := at.Add(time.Hour)\nif later.Sub(at) < time.Minute { t.Fatal() }",
		"two":      "a := time.Now()\nb := time.Since(a)\nc := time.Since(a)\nif b < c { t.Log() }",
	}
	for name, body := range clean {
		got, err := wallClockOffenders("x_test.go", []byte(head+"func TestX(t *testing.T) {\n"+body+"\n}\n"))
		if err != nil || len(got) != 0 {
			t.Errorf("%s: flagged %v (%v), want none", name, got, err)
		}
	}
	if !perfTagged([]byte("//go:build perf\n\npackage p\n")) || !perfTagged([]byte("//go:build linux && perf\n\npackage p\n")) || perfTagged([]byte("package p\n// go:build perf\n")) || perfTagged([]byte("//go:build !race\n\npackage p\n")) {
		t.Error("the perf tag is read wrong")
	}
}

// Test: no test file outside the perf tier compares a measured wall-clock time
// with a bar; the ones that do are held on a list that only shrinks, and
// files tagged perf are named *_perf_test.go.
//
// What it costs when this fails: a test whose verdict is how fast the machine
// ran it goes red under load and says nothing about the code.
func TestNoWallClockAssertionOutsideThePerfTier(t *testing.T) {
	t.Parallel()
	list, err := os.ReadFile(wallClockHeld)
	if err != nil {
		t.Fatal(err)
	}
	held := map[string]bool{}
	for l := range strings.SplitSeq(string(list), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			held[l] = true
		}
	}
	var hits []string
	found := map[string]bool{}
	for p, f := range repoTree(t) {
		if !strings.HasSuffix(p, "_test.go") || strings.Contains(p, "/testdata/") {
			continue
		}
		if perfTagged(f.Data) {
			if !strings.HasSuffix(p, "_perf_test.go") {
				hits = append(hits, p+": tagged perf and not named *_perf_test.go")
			}
			continue
		}
		offs, err := wallClockOffenders(p, f.Data)
		if err != nil {
			t.Errorf("%s does not parse: %v", p, err)
			continue
		}
		for _, o := range offs {
			found[o] = true
			if !held[o] {
				hits = append(hits, fmt.Sprintf("%s compares a measured wall-clock time with a bar: it belongs in a *_perf_test.go file tagged perf (task perf)", o))
			}
		}
	}
	for h := range held {
		if !found[h] {
			hits = append(hits, h+": on "+wallClockHeld+" and no longer offends, so take it off")
		}
	}
	slices.Sort(hits)
	if len(hits) > 0 {
		t.Errorf("%d tests and the held list disagree:\n  %s", len(hits), strings.Join(hits, "\n  "))
	}
}
