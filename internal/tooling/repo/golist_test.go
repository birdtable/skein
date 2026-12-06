package repo

import (
	"bytes"
	"errors"
	"fmt"
	"go/build"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/go-testkit"
)

var (
	goImportsOnce    sync.Once
	goImportsModule  string
	goImportsPackage map[string][]string
	goImportsErr     string
)

// goImports is every package in the module, path to its non-test imports,
// and the module's path. It is read once for the whole test run, in this
// process, which the rows of the hard-rule table share with the
// tests they repeat; a caller only reads the map.
func goImports(t *testing.T) (module string, imports map[string][]string) {
	t.Helper()
	goImportsOnce.Do(func() {
		goImportsModule, goImportsPackage, goImportsErr = readImports()
	})
	if goImportsErr != "" {
		t.Fatal(goImportsErr)
	}
	return goImportsModule, goImportsPackage
}

// readImports is goImports' read, with a failure as text: the packages
// go list ./... names, each read with go/build as go list reads it, its
// non-test imports sorted, and no child run. Its folders are the
// shared tree's (repoTree), so the tree is still read once; a folder go
// leaves out of ./... is left out here too: one in testdata, one whose
// name starts with . or _, and one in a module of its own.
func readImports() (module string, imports map[string][]string, fail string) {
	tree, err := treeOnce()
	if err != nil {
		return "", nil, "the tree: " + err.Error()
	}
	for _, line := range strings.Split(string(tree["go.mod"].Data), "\n") {
		if m, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			module = strings.Trim(strings.TrimSpace(m), `"`)
			break
		}
	}
	if module == "" {
		return "", nil, "go.mod names no module"
	}
	dirs := map[string]bool{}
	for rel := range tree {
		if strings.HasSuffix(rel, ".go") && inModule(tree, path.Dir(rel)) {
			dirs[path.Dir(rel)] = true
		}
	}
	root := filepath.Join("..", "..", "..")
	imports = map[string][]string{}
	for dir := range dirs {
		pkg, err := build.Default.ImportDir(filepath.Join(root, filepath.FromSlash(dir)), 0)
		var none *build.NoGoError
		switch {
		case errors.As(err, &none) && len(pkg.TestGoFiles)+len(pkg.XTestGoFiles) == 0:
			continue
		case err != nil && !errors.As(err, &none):
			return "", nil, "reading the module's imports: " + dir + ": " + err.Error()
		}
		p := module
		if dir != "." {
			p += "/" + dir
		}
		imports[p] = pkg.Imports
	}
	if len(imports) < 10 || imports[module+"/cmd/skein"] == nil {
		return "", nil, fmt.Sprintf("found %d packages and no cmd/skein, so this checked nothing", len(imports))
	}
	return module, imports, ""
}

// inModule is whether dir, a folder of the tree, is one go list ./... reads:
// none of its folders is testdata or starts with . or _, and no go.mod but
// the module's own is above it.
func inModule(tree map[string]treeFile, dir string) bool {
	if dir == "." {
		return true
	}
	parts := strings.Split(dir, "/")
	for i, part := range parts {
		if part == "testdata" || strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
			return false
		}
		if _, nested := tree[strings.Join(parts[:i+1], "/")+"/go.mod"]; nested {
			return false
		}
	}
	return true
}

// goCommand runs go in dir and returns what it printed; a failure carries what
// it printed to both streams (go tool hatch says its findings on stdout). It is
// the one place the package's tests run go, so the
// machine-reads baseline holds one line for all of them.
func goCommand(dir string, args ...string) ([]byte, error) { return goCommandEnv(dir, nil, args...) }

// goCommandEnv is goCommand with env set over what the run passes on, as a
// GOOS for another system's build.
func goCommandEnv(dir string, env []string, args ...string) ([]byte, error) {
	c := exec.Command("go", args...) //nolint:noctx,gosec // a local command of fixed arguments
	c.Dir = dir
	if env != nil {
		c.Env = append(testkit.Clean(os.Environ()), env...)
	}
	var stderr bytes.Buffer
	c.Stderr = &stderr
	out, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)+"\n"+stderr.String()))
	}
	return out, nil
}
