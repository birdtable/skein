package repo

// The launcher contract's page (#2375): docs/launchers.md has a section for
// each method of spec.Launcher, read from the interface so a method added
// later reds the page, quotes each method's own comment, gives the suite's
// command for a package that runs it, and shows a sample handle that
// spec.CheckHandle accepts.

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// launcherMethod is one method of spec.Launcher, with its comment.
type launcherMethod struct{ name, doc string }

// launcherMethods is every method of spec.Launcher, the roles it embeds
// included, read from the Go files of kernel/spec.
func launcherMethods(t *testing.T, dir string) []launcherMethod {
	t.Helper()
	fset := token.NewFileSet()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	ifaces := map[string]*ast.InterfaceType{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, sp := range gd.Specs {
				if ts, ok := sp.(*ast.TypeSpec); ok {
					if it, ok := ts.Type.(*ast.InterfaceType); ok {
						ifaces[ts.Name.Name] = it
					}
				}
			}
		}
	}
	var out []launcherMethod
	var walk func(name string)
	walk = func(name string) {
		it := ifaces[name]
		if it == nil {
			t.Fatalf("kernel/spec has no interface %s", name)
		}
		for _, m := range it.Methods.List {
			if len(m.Names) == 0 { // an embedded role
				if id, ok := m.Type.(*ast.Ident); ok {
					walk(id.Name)
				}
				continue
			}
			out = append(out, launcherMethod{m.Names[0].Name, strings.Join(strings.Fields(m.Doc.Text()), " ")})
		}
	}
	walk("Launcher")
	return out
}

// docSection is the text of doc under the heading "## name", to the next one.
func docSection(doc, name string) (string, bool) {
	_, rest, ok := strings.Cut(doc, "\n## "+name+"\n")
	if !ok {
		return "", false
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	return body, true
}

// launcherDocMissing is each way doc fails the contract page's rules.
func launcherDocMissing(t *testing.T, doc, specDir, root string) []string {
	t.Helper()
	var bad []string
	for _, m := range launcherMethods(t, specDir) {
		body, ok := docSection(doc, m.name)
		if !ok {
			bad = append(bad, "no section for "+m.name)
			continue
		}
		if m.doc == "" {
			continue
		}
		quoted := strings.Join(strings.Fields(strings.ReplaceAll(body, "> ", "")), " ")
		if !strings.Contains(quoted, m.doc) {
			bad = append(bad, m.name+"'s section does not quote its comment: "+m.doc)
		}
	}
	// The suite's command names a package that runs the suite.
	cmd := regexp.MustCompile(`go test \./(internal/adapters/launcher/[a-z]+)/ -run (\w+)`).FindStringSubmatch(doc)
	if cmd == nil {
		return append(bad, "no go test line for the suite")
	}
	src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(cmd[1]), "contract_test.go"))
	if err != nil || !bytes.Contains(src, []byte("func "+cmd[2]+"(")) || !bytes.Contains(src, []byte("launchertest.Run(")) {
		bad = append(bad, "the suite's command "+cmd[0]+" is no test that runs launchertest.Run")
	}
	// The sample handle is the suite's: a handle CheckHandle takes.
	h := regexp.MustCompile("(?s)```json\n(.*?)\n```").FindStringSubmatch(doc)
	if h == nil {
		return append(bad, "no sample handle")
	}
	dec := json.NewDecoder(strings.NewReader(h[1]))
	dec.DisallowUnknownFields()
	var handle spec.Handle
	if err := dec.Decode(&handle); err != nil {
		return append(bad, "the sample handle does not parse: "+err.Error())
	}
	if err := spec.CheckHandle(handle.Launcher, handle); err != nil {
		bad = append(bad, "the sample handle: "+err.Error())
	}
	return bad
}

// What it costs when this fails: a launcher is written to a page that names
// a method the interface no longer has, or misses one it gained, and fails
// the suite on its first run.
func TestLauncherContractDoc(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	b, err := os.ReadFile(filepath.Join(root, "docs", "launchers.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	if bad := launcherDocMissing(t, doc, filepath.Join(root, "internal", "kernel", "spec"), root); len(bad) > 0 {
		t.Errorf("docs/launchers.md:\n%s", strings.Join(bad, "\n"))
	}
	for _, name := range []string{"Start", "Resume", "Close", "Send", "List", "State", "Name", "Capabilities", "CloseSettled", "Open", "Outside"} {
		if !slices.ContainsFunc(launcherMethods(t, filepath.Join(root, "internal", "kernel", "spec")), func(m launcherMethod) bool { return m.name == name }) {
			t.Errorf("the interface has no %s, so this test's list is stale", name)
		}
	}
	e, err := os.ReadFile(filepath.Join(root, "docs", "extending.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(e), "(launchers.md)") {
		t.Error("docs/extending.md does not link launchers.md")
	}
}

// The check finds a section renamed, and a handle of another version.
func TestLauncherContractDocFindsWhatItLooksFor(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	b, err := os.ReadFile(filepath.Join(root, "docs", "launchers.md"))
	if err != nil {
		t.Fatal(err)
	}
	specDir := filepath.Join(root, "internal", "kernel", "spec")
	for name, c := range map[string]struct{ from, to, want string }{
		"a method renamed": {"## Open\n", "## Attach\n", "no section for Open"},
		"another version":  {`"version": 1`, `"version": 2`, "version 2"},
		"a comment edited": {"It runs nothing: the person runs it.", "It runs it.", "does not quote"},
	} {
		doc := strings.Replace(string(b), c.from, c.to, 1)
		if doc == string(b) {
			t.Fatalf("%s: the page holds no %q", name, c.from)
		}
		if got := strings.Join(launcherDocMissing(t, doc, specDir, root), "\n"); !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
