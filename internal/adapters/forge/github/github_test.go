package github

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/standin"
)

// The ticket's state is read through the gh SKEIN_GH names, the issues
// route answering for a pull request too, and read again after the cache
// is let go. A gh that fails is an error, never "open" (R5).
//
// What it costs when this fails: a closed ticket reads as open and its held
// note wakes an agent for work that is gone.
func TestReadSaysAClosedTicketIsClosedAndAnUnreadableOneIsUnread(t *testing.T) {
	fake := standin.Place(t, t.TempDir(), "gh")
	state := filepath.Join(t.TempDir(), "issue.json")
	t.Setenv("SKEIN_GH", fake)
	t.Setenv("SKEIN_FAKE_GH_STATE", state)

	if _, err := (Reader{}).Read(context.Background(), "acme/shop#62"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("a ticket gh cannot find: %v", err)
	}
	for body, want := range map[string]string{
		`{"state":"open","milestone":{"title":"v0.2.1"}}`: "open|v0.2.1",
		`{"state":"closed","milestone":null}`:             "closed|",
	} {
		clear(cache)
		// the shared cache too: testkit's XDG_STATE_HOME turns it on
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		if err := os.WriteFile(state, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Reader{}.State(context.Background(), "acme/shop#62")
		if err != nil || got != want {
			t.Errorf("%s: %q, %v, want %q", body, got, err, want)
		}
	}
	if _, err := (Reader{}).Read(context.Background(), "acme/shop/62"); err == nil {
		t.Error("a ticket that is not owner/repo#N was read")
	}
	t.Setenv("SKEIN_GH", "")
	clear(cache)
	if _, err := (Reader{}).Read(context.Background(), "acme/shop#63"); err == nil || !strings.Contains(err.Error(), "SKEIN_GH") {
		t.Errorf("under go test with no SKEIN_GH: %v", err)
	}
}

// R8, D25: the forge only reads. run, the one place gh runs, refuses any gh
// call but a gh api read, before gh runs; and in the package's code, run is
// the one call that starts a program, and every call to it is gh api with no
// flag that writes.
//
// What it costs when this fails: skein closes, comments on or merges a
// ticket, or writes to a repo, on a gh line nobody reviewed as a write.
func TestTheForgeOnlyReads(t *testing.T) {
	t.Setenv("SKEIN_GH", "/nonexistent/gh")
	for _, args := range [][]string{
		{"issue", "close", "1"}, {"pr", "merge", "2"}, {"api", "-X", "POST", "repos/a/b/issues"},
		{"api", "--method=PATCH", "repos/a/b"}, {"api", "-f", "body=x", "repos/a/b/issues/1/comments"},
		{"api", "--input", "x.json", "repos/a/b"}, {},
		{"api", "-XDELETE", "repos/a/b"}, {"api", "-XPUT", "repos/a/b"}, {"api", "-iXPOST", "repos/a/b"},
		{"api", "repos/a/b", "-fbody=x"}, {"api", "repos/a/b", "-Fn=1"},
	} {
		if _, err := run(context.Background(), "x", args...); err == nil || strings.Contains(err.Error(), "nonexistent") {
			t.Errorf("gh %v was run, or refused only by the missing gh: %v", args, err)
		}
	}
	if why := readOnly([]string{"api", "repos/a/b/issues/1"}); why != "" {
		t.Errorf("a read refused: %s", why)
	}
	if why := readOnly([]string{"api", "-XGET", "repos/a/b/issues"}); why != "" {
		t.Errorf("a glued GET refused: %s", why)
	}
	for _, args := range [][]string{
		{"api", "-X", "PUT", "repos/a/b/contents/docs/runs/2026-12-09.md", "--input", "-"},
		{"api", "-X", "POST", "repos/a/b/pulls/1/merge", "--input", "-"},
		{"api", "-X", "POST", "repos/a/b/git/refs", "--input", "-"},
		{"api", "-X", "POST", "repos/a/b/git/refs/heads/main", "--input", "-"},
		{"api", "-X", "PATCH", "repos/a/b/git/blobs", "--input", "-"},
		{"api", "-X", "PATCH", "repos/a/b/git/refs/heads/../x", "--input", "-"},
		{"api", "-X", "DELETE", "repos/a/b/git/refs/heads/main", "--input", "-"},
		{"api", "-X", "POST", "repos/a/b/git/blobs", "--input", "body.json"},
		{"api", "-X", "POST", "repos/a/b/git/blobs", "--input", "-", "-f", "branch=other"},
	} {
		if why := dataWrite(args); why == "" {
			t.Errorf("gh %v passed as the run log's one write", args)
		}
	}

	readsOnlyInItsCode(t)
}

// readsOnlyInItsCode reads the package's code: run is its one call that
// starts a program, and every call to run is a gh api read.
func readsOnlyInItsCode(t *testing.T) {
	t.Helper()
	fset := token.NewFileSet()
	execs := 0
	for _, fn := range funcsOf(t, fset) {
		execs += callsIn(t, fset, fn)
	}
	if execs != 1 {
		t.Errorf("%d calls start a program, want run's one", execs)
	}
}

// funcsOf is every function of the package's code, its tests left out.
func funcsOf(t *testing.T, fset *token.FileSet) []*ast.FuncDecl {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []*ast.FuncDecl
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				out = append(out, fn)
			}
		}
	}
	return out
}

// callsIn checks fn's calls: one that starts a program, exec.Command or
// go-proc's proc.Run, is gh's alone; gh is called by run, whose every call
// is a gh api read, and by putData, the one write, alone. It is how
// many start a program.
func callsIn(t *testing.T, fset *token.FileSet, fn *ast.FuncDecl) int {
	t.Helper()
	execs := 0
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && (x.Name == "exec" && strings.HasPrefix(sel.Sel.Name, "Command") || x.Name == "proc" && sel.Sel.Name == "Run") {
				execs++
				if fn.Name.Name != "gh" {
					t.Errorf("%s: %s starts a program outside gh", fset.Position(call.Pos()), fn.Name.Name)
				}
			}
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "run" {
			checkRead(t, fset, call)
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "gh" && fn.Name.Name != "run" && fn.Name.Name != "putData" {
			t.Errorf("%s: %s runs gh, past run's reads and putData's one write", fset.Position(call.Pos()), fn.Name.Name)
		}
		return true
	})
	return execs
}

// checkRead holds one call run(ctx, what, args...) in the code to a gh api
// read: its first argument the literal "api", and no literal flag that
// writes.
func checkRead(t *testing.T, fset *token.FileSet, call *ast.CallExpr) {
	t.Helper()
	var lits []string
	for _, a := range call.Args[min(2, len(call.Args)):] {
		// "query=query {"+aliases+" }": a sum is held to its leading literal
		for {
			sum, ok := a.(*ast.BinaryExpr)
			if !ok || sum.Op != token.ADD {
				break
			}
			a = sum.X
		}
		if b, ok := a.(*ast.BasicLit); ok && b.Kind == token.STRING {
			lits = append(lits, strings.Trim(b.Value, "`\""))
		} else {
			lits = append(lits, "")
		}
	}
	if len(lits) == 0 || lits[0] != "api" {
		t.Errorf("%s: run is called with %q, not a gh api read", fset.Position(call.Pos()), lits)
		return
	}
	if why := readOnly(lits); why != "" {
		t.Errorf("%s: %s", fset.Position(call.Pos()), why)
	}
}
