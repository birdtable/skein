package repo

// Hard rule 9 (7.7) and R6: no token, key or password in skein's files, logs or record. gitleaks
// and kernel/redact hold the logs; this row holds the writers: no shipped Go writes a file whose
// path or content expression names token, secret, credential, password or apikey, directly or
// through a variable assigned from one in the same function. The one writer of a secret is the
// OS keychain adapter, and it is not a file (adapters/secret/oskeychain), so it is the one path
// let through, once it exists.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 9, Name: "no code writes a credential but the keychain adapter", Holds: rule09Holds, Planted: rule09Planted})
}

// credentialWord is a name that stands for a credential. A count of tokens a model used is no
// credential, so the plural, which skein's usage numbers carry, is let through.
var credentialWord = regexp.MustCompile(`(?i)(token($|[^s])|secret|credential|password|api[-_]?key)`)

// keychainWriter is the one folder that may write a secret (rule 9).
const keychainWriter = "internal/adapters/secret/oskeychain/"

// writeFuncs are the calls that write a file: write.File, and the os package's writers.
var writeFuncs = map[string][]string{"write": {"File"}, "os": {"WriteFile", "Create", "OpenFile", "Rename"}}

// namesCredential is whether e names a credential: an identifier or a string with one of the
// words in it, or a variable in tainted.
func namesCredential(e ast.Node, tainted map[string]bool) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			found = found || credentialWord.MatchString(x.Name) || tainted[x.Name]
		case *ast.BasicLit:
			found = found || x.Kind == token.STRING && credentialWord.MatchString(x.Value)
		}
		return !found
	})
	return found
}

// credentialTaint is the identifiers a function assigns from something that names a credential.
func credentialTaint(body ast.Node) map[string]bool {
	tainted := map[string]bool{}
	for range 3 {
		ast.Inspect(body, func(n ast.Node) bool {
			s, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for _, r := range s.Rhs {
				if !namesCredential(r, tainted) {
					continue
				}
				for _, l := range s.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						tainted[id.Name] = true
					}
				}
			}
			return true
		})
	}
	return tainted
}

// credentialWrites are the places in src (as name:line: call) where a write call has a
// credential's name among its arguments.
func credentialWrites(name string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		tainted := credentialTaint(fn.Body)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			s, ok := c.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			x, ok := s.X.(*ast.Ident)
			if !ok || !slices.Contains(writeFuncs[x.Name], s.Sel.Name) {
				return true
			}
			if slices.ContainsFunc(c.Args, func(a ast.Expr) bool { return namesCredential(a, tainted) }) {
				out = append(out, fmt.Sprintf("%s:%d: %s.%s", name, fset.Position(c.Pos()).Line, x.Name, s.Sel.Name))
			}
			return true
		})
	}
	return out, nil
}

// rule09Holds is every credential write in the Go that ships.
func rule09Holds(t *testing.T) []string {
	t.Helper()
	tree := repoTree(t)
	var out []string
	read := 0
	for _, rel := range filesIn(t, func(rel string) bool {
		return goSource(rel) && !strings.HasPrefix(rel, "internal/tooling/") && !strings.HasPrefix(rel, keychainWriter)
	}) {
		read++
		w, err := credentialWrites(rel, tree[rel].Data)
		if err != nil {
			return []string{err.Error()}
		}
		for _, h := range w {
			out = append(out, h+" writes a file named for a credential (R6); the OS keychain adapter is the one writer of a secret")
		}
	}
	if read < 100 {
		return []string{fmt.Sprintf("%d Go files read: the walk missed the tree", read)}
	}
	return out
}

// rule09Planted is the scan over a package that writes a token to a file.
func rule09Planted(*testing.T) []string {
	w, err := credentialWrites("internal/app/query/x.go", []byte(`package query

import "os"

func save(tokenPath string) { _ = os.WriteFile(tokenPath, nil, 0o600) }
`))
	if err != nil {
		return []string{err.Error()}
	}
	return w
}

// What it costs when this fails: a credential lands in a file skein writes, in the clear, where
// a log, a backup or a push can carry it out, and R6's "skein holds no credential" is a sentence.
func TestRule09(t *testing.T) {
	for _, f := range rule09Holds(t) {
		t.Error(f)
	}
}

// The scan finds a write by the path's name, through a variable and by the content, and leaves
// a token count, a read and a write of another file alone.
func TestTheRule09ScanFindsACredentialWrite(t *testing.T) {
	src := []byte(`package x

import "os"

func byPath(tokenPath string) { _ = os.WriteFile(tokenPath, nil, 0o600) }
func byLiteral(dir string)    { _ = os.WriteFile(dir+"/api_token", nil, 0o600) }
func viaVar(dir string) {
	p := dir + "/credentials.json"
	_, _ = os.Create(p)
}
func byContent(password []byte) { _ = os.WriteFile("out", password, 0o600) }
func counts(c Usage)            { _ = os.WriteFile("usage", c.Tokens, 0o600) }
func reads(tokenPath string)    { _, _ = os.ReadFile(tokenPath) }
func other()                    { _ = os.WriteFile("skein.toml", nil, 0o600) }
`)
	got, err := credentialWrites("x.go", src)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"x.go:5: os.WriteFile", "x.go:6: os.WriteFile", "x.go:9: os.Create", "x.go:11: os.WriteFile"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}
