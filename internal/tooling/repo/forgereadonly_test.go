package repo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// forgeRoot is where R8 holds gh: every package below it, now and later.
const forgeRoot = "internal/adapters/forge/"

// forgeShim is the one package below forgeRoot that is not the forge: gh as an agent runs it,
// which hands the agent's own calls to the real gh and so names every write flag and verb to
// tell them apart (#3586). It reads nothing for skein; gate/runs.txt names it and R8 lets it
// run a program.
const forgeShim = forgeRoot + "github/shim/"

// ghWriteFlags are gh api's flags that make a call write: a method other than GET, or a field or
// input, which turns it into a POST. ghWriteMethods are the methods themselves.
func ghWriteFlags() []string {
	return []string{"-X", "--method", "-f", "--raw-field", "-F", "--field", "--input"}
}

func ghWriteMethods() []string { return []string{"POST", "PATCH", "PUT", "DELETE"} }

// ghReads are the gh calls a forge may make, by their first words: a gh api call (a GET while
// no write flag is in it), and the views.
func ghReads() [][]string {
	return [][]string{{"api"}, {"issue", "view"}, {"pr", "view"}, {"pr", "checks"}}
}

// The forge's one write (#4694): a run log's day file through the contents API, gh api -X PUT,
// written only in writeFile's funcs, putContents, which runs it, and contentsPut, its guard.
const writeFile = "runlog.go"

func forgeWriteFuncs() []string { return []string{"putContents", "contentsPut"} }

func forgeWriteWords() []string { return []string{"-X", "PUT", "--input"} }

// forgeWriteFaults reads the forge's Go (its tests left out) as syntax and names, file and line,
// each way a gh write could be reached: a program started outside a func named gh; gh called
// by any func but run and the one write's putContents; a call to
// run whose words are not one of ghReads, or that hands it a list the code cannot be read for
// (args...); a write flag or method written anywhere but the writes list the adapter's own
// guard refuses with; and a writes list short of any of them, which would weaken that guard.
func forgeWriteFaults(files map[string][]byte) []string {
	var faults []string
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	fset := token.NewFileSet()
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, files[name], 0)
		if err != nil {
			faults = append(faults, fmt.Sprintf("%s: not read: %v", name, err))
			continue
		}
		faults = append(faults, forgeFileFaults(fset, f)...)
	}
	return faults
}

func forgeFileFaults(fset *token.FileSet, f *ast.File) []string {
	var faults []string
	at := func(n ast.Node, format string, a ...any) {
		faults = append(faults, fmt.Sprintf("%s: ", fset.Position(n.Pos()))+fmt.Sprintf(format, a...))
	}
	guarded := map[*ast.BasicLit]bool{}
	if path.Base(fset.Position(f.Pos()).Filename) == writeFile {
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil && slices.Contains(forgeWriteFuncs(), fn.Name.Name) {
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if b, ok := n.(*ast.BasicLit); ok {
						if w, ok := literal(b); ok && slices.Contains(forgeWriteWords(), w) {
							guarded[b] = true
						}
					}
					return true
				})
			}
		}
	}
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.VAR {
			for _, s := range g.Specs {
				vs := s.(*ast.ValueSpec) //nolint:forcetypeassert // a var declaration's specs are ValueSpecs
				for i, id := range vs.Names {
					if id.Name == "writes" && i < len(vs.Values) {
						got := guardList(vs.Values[i], guarded)
						for _, w := range ghWriteFlags() {
							if !slices.Contains(got, w) {
								at(id, "writes leaves out %s, so the forge's guard lets that write through", w)
							}
						}
					}
				}
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if n.Body != nil {
				funcFaults(n, at, guarded)
			}
		case *ast.BasicLit:
			if s, ok := literal(n); ok && !guarded[n] && writeWord(s) {
				at(n, "%q writes: a forge reads only (R8, D25)", s)
			}
		}
		return true
	})
	return faults
}

// guardList is the strings of the writes list's composite literal, each marked guarded.
func guardList(e ast.Expr, guarded map[*ast.BasicLit]bool) []string {
	var out []string
	if cl, ok := e.(*ast.CompositeLit); ok {
		for _, el := range cl.Elts {
			if b, ok := el.(*ast.BasicLit); ok {
				if s, ok := literal(b); ok {
					guarded[b] = true
					out = append(out, s)
				}
			}
		}
	}
	return out
}

func funcFaults(fn *ast.FuncDecl, at func(ast.Node, string, ...any), guarded map[*ast.BasicLit]bool) {
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if x, ok := sel.X.(*ast.Ident); ok && startsProgram(x.Name, sel.Sel.Name) && fn.Name.Name != "gh" {
				at(call, "%s calls %s.%s: only gh starts gh", fn.Name.Name, x.Name, sel.Sel.Name)
			}
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "gh" && fn.Name.Name != "run" && fn.Name.Name != "putContents" {
			at(call, "%s calls gh: only run's reads and putContents's one write do", fn.Name.Name)
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "run" && fn.Name.Name != "run" {
			if call.Ellipsis.IsValid() {
				at(call, "run is handed a list (...), whose words the code does not show")
				return true
			}
			if q, isQuery := graphqlQuery(call); isQuery {
				// gh api graphql -f query=<a query>: a POST that reads, which the adapter's own
				// guard (graphqlRead) holds to a query with no mutation in its text
				if q == nil {
					at(call, "run asks gh api graphql for more than one -f query=query ... (or query={ ...) with no mutation in it")
				} else {
					guarded[q] = true
				}
				return true
			}
			var words []string
			for _, a := range call.Args[min(2, len(call.Args)):] {
				b, _ := a.(*ast.BasicLit)
				s, _ := literal(b)
				words = append(words, s)
			}
			if !slices.ContainsFunc(ghReads(), func(r []string) bool { return len(words) >= len(r) && slices.Equal(words[:len(r)], r) }) {
				at(call, "run is called as gh %q, not one of the reads %q", words, ghReads())
			}
		}
		return true
	})
}

// graphqlQuery reads a call of run as gh api graphql: isQuery says it is one, and flag is its
// "-f" literal when the call is exactly "api", "graphql", "-f" and a query written out as text
// that starts query=query or query={ with no mutation or subscription in its literal parts;
// flag is nil for any other shape.
func graphqlQuery(call *ast.CallExpr) (flag *ast.BasicLit, isQuery bool) {
	word := func(i int) string {
		if i >= len(call.Args) {
			return ""
		}
		b, _ := call.Args[i].(*ast.BasicLit)
		s, _ := literal(b)
		return s
	}
	if word(2) != "api" || word(3) != "graphql" {
		return nil, false
	}
	if len(call.Args) != 6 || word(4) != "-f" {
		return nil, true
	}
	var first string
	bad := false
	ast.Inspect(call.Args[5], func(n ast.Node) bool {
		if b, ok := n.(*ast.BasicLit); ok {
			if s, ok := literal(b); ok {
				if first == "" {
					first = s
				}
				low := strings.ToLower(s)
				bad = bad || strings.Contains(low, "mutation") || strings.Contains(low, "subscription")
			}
		}
		return true
	})
	if bad || !strings.HasPrefix(first, "query=query") && !strings.HasPrefix(first, "query={") {
		return nil, true
	}
	f, _ := call.Args[4].(*ast.BasicLit)
	return f, true
}

func startsProgram(pkg, fn string) bool {
	return pkg == "exec" && strings.HasPrefix(fn, "Command") || pkg == "proc" && (fn == "Run" || fn == "Start") ||
		pkg == "os" && fn == "StartProcess" || pkg == "syscall" && strings.HasPrefix(fn, "Exec")
}

func literal(b *ast.BasicLit) (string, bool) {
	if b == nil || b.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(b.Value)
	return s, err == nil
}

// writeWord is a literal that is a write flag (alone, or with its value after =) or a method.
func writeWord(s string) bool {
	flag, _, _ := strings.Cut(s, "=")
	return slices.Contains(ghWriteFlags(), flag) || slices.Contains(ghWriteMethods(), strings.ToUpper(s))
}

// The forge only reads (#1984, R8, D25), but for its one write, a run log's day file, written
// only in runlog.go's putContents (#4694): no other gh write is reachable from
// internal/adapters/forge, read from outside the adapter, so a change to the adapter and its own
// test together cannot let one through.
//
// What it costs when this fails: a later reader adds gh issue comment or gh pr edit beside the
// reads, and skein writes to the project's forge with nothing but a convention against it.
func TestForgeReadsOnly(t *testing.T) {
	t.Parallel()
	files := map[string][]byte{}
	for p, f := range repoTree(t) {
		if strings.HasPrefix(p, forgeRoot) && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") && !strings.HasPrefix(p, forgeShim) {
			files[p] = f.Data
		}
	}
	if len(files) == 0 {
		t.Fatalf("no Go below %s: the forge moved, and this test reads nothing", forgeRoot)
	}
	for _, f := range forgeWriteFaults(files) {
		t.Error(f)
	}
	// the tree's run calls are reads: at least one is seen, or the test reads the wrong code
	calls := 0
	for _, b := range files {
		calls += strings.Count(string(b), "run(ctx, ")
	}
	if calls == 0 {
		t.Errorf("no call to run below %s: the forge's one gh call moved, and this test holds nothing", forgeRoot)
	}

	// controls: each planted write reds, naming its file and line
	const ok = "package github\nvar writes = []string{\"-X\", \"--method\", \"-f\", \"--raw-field\", \"-F\", \"--field\", \"--input\"}\n" +
		"func gh(ctx any, verb, what string, in []byte, args []string) ([]byte, error) { return proc.Run(ctx, args) }\n" +
		"func run(ctx any, what string, args ...string) ([]byte, error) { return gh(ctx, \"read\", what, nil, args) }\n" +
		"func read(ctx any) { run(ctx, \"x\", \"api\", \"repos/a/b\"); run(ctx, \"x\", \"pr\", \"view\", \"1\") }\n" +
		"func graph(ctx any) { run(ctx, \"x\", \"api\", \"graphql\", \"-f\", \"query=query { x }\"+m()) }\n"
	const write = "package github\n" +
		"func putContents(ctx any, p string, b []byte) ([]byte, error) { a := []string{\"api\", \"-X\", \"PUT\", p, \"--input\", \"-\"}; contentsPut(a); return gh(ctx, \"write\", p, b, a) }\n" +
		"func contentsPut(a []string) string { if a[1] != \"-X\" || a[2] != \"PUT\" || a[4] != \"--input\" { return \"no\" }; return \"\" }\n"
	if fs := forgeWriteFaults(map[string][]byte{"forge.go": []byte(ok), writeFile: []byte(write)}); len(fs) != 0 {
		t.Errorf("control, reads and the one write: %q", fs)
	}
	for _, c := range []struct{ file, plant, want string }{
		{"forge.go", write[len("package github\n"):], `"PUT" writes`},
		{writeFile, "func other(ctx any) { gh(ctx, \"write\", \"x\", nil, []string{\"api\", \"-X\", \"DELETE\", \"x\"}) }", "other calls gh"},
		{writeFile, "func other() []string { return []string{\"api\", \"-X\", \"PUT\"} }", `"-X" writes`},
		{writeFile, "func putContents2(ctx any) { gh(ctx, \"write\", \"x\", nil, nil) }", "putContents2 calls gh"},
	} {
		files := map[string][]byte{"forge.go": []byte(ok), writeFile: []byte(write)}
		if c.file == "forge.go" {
			files[c.file] = []byte(ok + c.plant)
		} else {
			files[c.file] = []byte(write + c.plant + "\n")
		}
		if fs := forgeWriteFaults(files); !slices.ContainsFunc(fs, func(f string) bool { return strings.Contains(f, c.want) }) {
			t.Errorf("planted %s in %s: want a fault with %q, got %q", c.plant, c.file, c.want, fs)
		}
	}
	for _, c := range []struct{ plant, want string }{
		{"func c(ctx any) { run(ctx, \"x\", \"issue\", \"comment\", \"1\", \"--body\", \"hi\") }", "forge.go:7:"},
		{"func c(ctx any) { run(ctx, \"x\", \"pr\", \"merge\", \"2\") }", "not one of the reads"},
		{"func c(ctx any) { run(ctx, \"x\", \"api\", \"-X\", \"POST\", \"repos/a/b/issues\") }", `"-X" writes`},
		{"func c(ctx any) { run(ctx, \"x\", \"api\", \"--method=PATCH\", \"repos/a/b\") }", `"--method=PATCH" writes`},
		{"func c(ctx any) { run(ctx, \"x\", \"api\", \"-f\", \"body=x\", \"repos/a/b/issues/1/comments\") }", `"-f" writes`},
		{"func c(ctx any, a []string) { run(ctx, \"x\", a...) }", "handed a list"},
		{"func c() { exec.Command(\"gh\", \"release\", \"create\") }", "only gh starts gh"},
		{"var m = \"DELETE\"", `"DELETE" writes`},
		{"func c(ctx any) { run(ctx, \"x\", \"api\", \"graphql\", \"-f\", \"query=mutation { x }\") }", "more than one -f query"},
		{"func c(ctx any) { run(ctx, \"x\", \"api\", \"graphql\", \"-f\", \"body=x\") }", "more than one -f query"},
		{"func c(ctx any) { run(ctx, \"x\", \"api\", \"graphql\", \"-F\", \"query=query { x }\") }", "more than one -f query"},
	} {
		fs := forgeWriteFaults(map[string][]byte{"forge.go": []byte(ok + c.plant + "\n")})
		if !slices.ContainsFunc(fs, func(f string) bool { return strings.Contains(f, c.want) }) {
			t.Errorf("planted %s: want a fault with %q, got %q", c.plant, c.want, fs)
		}
	}
	short := strings.Replace(ok, `, "--input"`, "", 1)
	if fs := forgeWriteFaults(map[string][]byte{"forge.go": []byte(short)}); len(fs) != 1 || !strings.Contains(fs[0], "leaves out --input") {
		t.Errorf("control, a writes list short of --input: %q", fs)
	}
}
