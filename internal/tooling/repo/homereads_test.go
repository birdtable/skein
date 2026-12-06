package repo

// #3455: skein's folders are read once, by internal/adapters/dirs at the
// entry, cmd/skein, and handed down as a paths.Dirs. No other file of the
// program reads the home or an XDG folder variable for a folder, so two
// commands never disagree on where the state is, and a relative XDG_*
// reads as unset in one place. Test files place their fixtures under the
// HOME their testkit gives them, and are not the program.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"bytes"
)

// homeVars are the variables that name a folder skein keeps its files in,
// or the home they default under.
func homeVars() []string {
	return []string{"HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME"}
}

// homeReaders are the places a folder may be read: the kernel's paths,
// which name the folders, and the entry, which reads them.
func homeReaders() []string { return []string{"internal/kernel/paths/", "cmd/skein/"} }

// homeExempt are the reads of the account's home that are not skein's
// folders, kept by #3455: cswap's own folder, and the HOME git is handed,
// since gitrun hands git none of this process's environment.
func homeExempt() []string {
	return []string{
		"internal/adapters/account/cswap/accounts.go",
		"internal/adapters/git/run.go",
		"internal/adapters/gitread/run.go",
	}
}

// homeReads is each read of the home or an XDG folder variable in the Go
// source src of file: os.UserHomeDir, os.UserConfigDir, or os.Getenv or
// os.LookupEnv of one of homeVars by its name.
func homeReads(file string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	osName := ""
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p == "os" {
			osName = "os"
			if im.Name != nil {
				osName = im.Name.Name
			}
		}
	}
	if osName == "" || osName == "_" {
		return nil, nil
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); !ok || x.Name != osName {
			return true
		}
		at := fset.Position(call.Pos())
		switch sel.Sel.Name {
		case "UserHomeDir", "UserConfigDir":
			out = append(out, fmt.Sprintf("%s:%d: os.%s", file, at.Line, sel.Sel.Name))
		case "Getenv", "LookupEnv":
			if len(call.Args) != 1 {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if name, err := strconv.Unquote(lit.Value); err == nil && slices.Contains(homeVars(), name) {
				out = append(out, fmt.Sprintf("%s:%d: os.%s(%q)", file, at.Line, sel.Sel.Name, name))
			}
		}
		return true
	})
	return out, nil
}

// homeReadFaults is every read homeReads finds in the program's Go files in
// tree outside homeReaders and homeExempt.
func homeReadFaults(tree map[string]treeFile) ([]string, error) {
	var out []string
	for p, tf := range tree {
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || slices.Contains(homeExempt(), p) || strings.Contains(p, "/testdata/") {
			continue
		}
		if slices.ContainsFunc(homeReaders(), func(dir string) bool { return strings.HasPrefix(p, dir) }) {
			continue
		}
		reads, err := homeReads(p, tf.Data)
		if err != nil {
			return nil, err
		}
		out = append(out, reads...)
	}
	slices.Sort(out)
	return out, nil
}

// What it costs when this fails: a command reads its own state folder from
// the environment where another reads it from the Dirs the entry handed
// down, so the two write to different folders, or a relative XDG_STATE_HOME
// names a folder under wherever the command ran.
func TestNoFileReadsTheHomeForAFolder(t *testing.T) {
	t.Parallel()
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	faults, err := homeReadFaults(tree)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range faults {
		t.Errorf("%s: skein's folders come from the paths.Dirs cmd/skein reads once and hands down (#3455)", f)
	}
	for _, p := range homeExempt() {
		if _, ok := tree[p]; !ok {
			t.Errorf("%s is exempt and no longer tracked: take it off homeExempt", p)
		}
	}

	// planted: the read the ticket names, in a package that is handed its
	// folders, is found; one in the entry, or by another variable, is not.
	jobs, ok := tree["internal/jobs/jobs.go"]
	if !ok {
		t.Fatal("internal/jobs/jobs.go is not tracked, so the planted read has nowhere to go")
	}
	planted := map[string]treeFile{
		"internal/jobs/jobs.go":   {Data: append(bytes.Replace(jobs.Data, []byte("\npackage jobs\n"), []byte("\npackage jobs\n\nimport \"os\"\n"), 1), "\nvar _ = os.Getenv(\"XDG_STATE_HOME\")\n"...)},
		"internal/jobs/other.go":  {Data: []byte("package jobs\n\nimport sys \"os\"\n\nfunc home() (string, error) { return sys.UserHomeDir() }\n")},
		"cmd/skein/entry.go":      {Data: []byte("package main\n\nimport \"os\"\n\nvar _ = os.Getenv(\"HOME\")\n")},
		"internal/jobs/path.go":   {Data: []byte("package jobs\n\nimport \"os\"\n\nvar _ = os.Getenv(\"PATH\")\n")},
		"internal/jobs/x_test.go": {Data: []byte("package jobs\n\nimport \"os\"\n\nvar _ = os.Getenv(\"HOME\")\n")},
	}
	got, err := homeReadFaults(planted)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.Contains(got[0], `internal/jobs/jobs.go:`) || !strings.HasSuffix(got[0], `os.Getenv("XDG_STATE_HOME")`) ||
		!strings.HasSuffix(got[1], "internal/jobs/other.go:5: os.UserHomeDir") {
		t.Errorf("the planted reads were not found as they should be:\n%s", strings.Join(got, "\n"))
	}
}
