package repo

// Rule 12.1, principle 9: the ledger's chain has no
// key to set. No key skein.toml, machine.toml, a kind's or an agent's file
// accepts, and no flag of any command, names the chain, the ledger or a hash
// with a boolean value, and the ledger package reads no environment and no
// configuration. The allowed list is empty: "no key to set" is a promise one
// convenience flag would break.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A boolName is one boolean key or flag, by its name and where it is declared.
type boolName struct{ name, at string }

// The chain has no off switch: no boolean key or flag names it, and the
// ledger reads neither the environment nor the configuration.
//
// What it costs when this fails: one key or flag lets a person, or an agent
// that can edit a config file, turn off the record that proves what the
// fleet did, and the chain proves nothing.
func TestTheChainHasNoOffSwitch(t *testing.T) {
	t.Parallel()
	r := root(t)
	// Where the files' keys are declared, their structs and the config key
	// table, and where every command's flags are.
	keyDirs := []string{"internal/formation", "internal/machine", "internal/config"}
	flagDirs := []string{"internal/surfaces/cli/root", "internal/cli/cmd", "cmd/skein", "cmd/internal/wire"}
	// allowed is the keys and flags that may name the chain with a boolean: none, ever.
	allowed := map[string]bool{}
	var found []boolName
	for _, d := range keyDirs {
		found = append(found, boolKeys(t, r, d)...)
	}
	for _, d := range flagDirs {
		found = append(found, boolFlags(t, r, d)...)
	}
	if len(found) == 0 {
		t.Fatal("no boolean key or flag found at all: the test reads nothing")
	}
	for _, b := range found {
		if chainSwitch(b.name) && !allowed[b.name] {
			t.Errorf("%s: %q is a boolean that names the chain, the ledger or a hash: the chain has no off switch", b.at, b.name)
		}
	}
	for _, f := range ledgerReads(t, r) {
		t.Error(f)
	}
}

// chainSwitch is whether name names the chain, the ledger or a hash: the
// parts of a name that make a boolean a switch for the chain.
func chainSwitch(name string) bool {
	n := strings.ToLower(name)
	return slices.ContainsFunc([]string{"chain", "ledger", "hash"}, func(w string) bool { return strings.Contains(n, w) })
}

// goFiles parses dir's Go files, its tests left out, with the string
// constants they declare.
func goFiles(t *testing.T, r, dir string) (*token.FileSet, []*ast.File, map[string]string) {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(r, dir))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	consts := map[string]string{}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(r, dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
		collectConsts(f, consts)
	}
	return fset, files, consts
}

// collectConsts adds f's string constants to consts, by name.
func collectConsts(f *ast.File, consts map[string]string) {
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			v, ok := s.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, n := range v.Names {
				if i < len(v.Values) {
					if s, ok := stringOf(v.Values[i], nil); ok {
						consts[n.Name] = s
					}
				}
			}
		}
	}
}

// stringOf is e's string: a literal, or a constant of the package.
func stringOf(e ast.Expr, consts map[string]string) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, err := strconv.Unquote(x.Value)
			return s, err == nil
		}
	case *ast.Ident:
		s, ok := consts[x.Name]
		return s, ok
	}
	return "", false
}

// boolKeys are dir's boolean keys: each struct field a TOML file fills with
// a bool, and each row of a key table whose typ is tBool.
func boolKeys(t *testing.T, r, dir string) []boolName {
	t.Helper()
	fset, files, consts := goFiles(t, r, dir)
	var out []boolName
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Field:
				if name, ok := tomlBool(x); ok {
					out = append(out, boolName{name, fset.Position(x.Pos()).String()})
				}
			case *ast.CompositeLit:
				if name, ok := boolRow(x, consts); ok {
					out = append(out, boolName{name, fset.Position(x.Pos()).String()})
				}
			}
			return true
		})
	}
	return out
}

// tomlBool is the TOML key of a bool field, or of a pointer to one.
func tomlBool(f *ast.Field) (string, bool) {
	if f.Tag == nil || !isBool(f.Type) {
		return "", false
	}
	tag, err := strconv.Unquote(f.Tag.Value)
	if err != nil {
		return "", false
	}
	name, _, _ := strings.Cut(reflect.StructTag(tag).Get("toml"), ",")
	return name, name != "" && name != "-"
}

func isBool(e ast.Expr) bool {
	if s, ok := e.(*ast.StarExpr); ok {
		e = s.X
	}
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "bool"
}

// boolRow is the name of a key table's row whose typ is tBool.
func boolRow(c *ast.CompositeLit, consts map[string]string) (string, bool) {
	var name string
	var named, isBoolRow bool
	for _, el := range c.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		switch k, _ := kv.Key.(*ast.Ident); {
		case k == nil:
		case k.Name == "name":
			name, named = stringOf(kv.Value, consts)
		case k.Name == "typ":
			v, _ := kv.Value.(*ast.Ident)
			isBoolRow = v != nil && v.Name == "tBool"
		}
	}
	return name, named && isBoolRow
}

// flagNameArg is which argument of a call that declares a boolean flag is
// its name, and false for a call that declares none.
func flagNameArg(method string) (int, bool) {
	switch method {
	case "Bool", "BoolP", "BoolFunc", "BoolFuncP":
		return 0, true
	case "BoolVar", "BoolVarP":
		return 1, true
	}
	return 0, false
}

// boolFlags are dir's boolean flags, by the name each declaration gives.
func boolFlags(t *testing.T, r, dir string) []boolName {
	t.Helper()
	fset, files, consts := goFiles(t, r, dir)
	var out []boolName
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			i, ok := flagNameArg(sel.Sel.Name)
			if !ok || i >= len(call.Args) {
				return true
			}
			name, ok := stringOf(call.Args[i], consts)
			if !ok {
				name = exprText(call.Args[i]) // a name from another package: its identifier still says what it is
			}
			out = append(out, boolName{name, fset.Position(call.Pos()).String()})
			return true
		})
	}
	return out
}

// exprText is e as it reads, for a flag name the test cannot resolve.
func exprText(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprText(x.X) + "." + x.Sel.Name
	}
	return fmt.Sprintf("%T", e)
}

// ledgerReads are the ledger's reads of a switch: a call that reads the
// environment and an import of the config. paths reads none:
// the ledger is handed its folders as a Dirs.
func ledgerReads(t *testing.T, r string) []string {
	t.Helper()
	// The calls and imports that would let the ledger read a switch: the
	// process's environment and the config.
	calls := map[string][]string{
		"os": {"Getenv", "LookupEnv", "Environ"},
	}
	imports := []string{"internal/config", "internal/machine", "internal/formation"}
	fset, files, _ := goFiles(t, r, "internal/facts/ledger")
	var out []string
	for _, f := range files {
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			for _, bad := range imports {
				if strings.HasSuffix(p, "/"+bad) {
					out = append(out, fmt.Sprintf("%s: the ledger imports %s, and a config value could turn the chain off", fset.Position(im.Pos()), p))
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && slices.Contains(calls[pkg.Name], sel.Sel.Name) {
				out = append(out, fmt.Sprintf("%s: the ledger reads %s.%s, and the environment could turn the chain off", fset.Position(sel.Pos()), pkg.Name, sel.Sel.Name))
			}
			return true
		})
	}
	return out
}
