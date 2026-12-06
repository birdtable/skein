package register

import (
	_ "embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// missingList is testdata/missing-tests.txt: the tests a row names that no
// _test.go file declares, each with its reason. A line is `B-014 TestIt:
// reason`. It only shrinks: a line whose test is declared again, or whose
// row no longer names it, is refused until it is taken out.
//
//go:embed testdata/missing-tests.txt
var missingList string

var (
	backticks = regexp.MustCompile("`([^`]+)`")
	testName  = regexp.MustCompile(`\b(?:Test|Fuzz)[A-Za-z0-9_]*\*?`)
	testFunc  = regexp.MustCompile(`(?m)^func ((?:Test|Fuzz)[A-Za-z0-9_]*)\(`)
)

// exists is whether a declared test is the name, or starts with a name that ends in *.
func exists(declared map[string]bool, n string) bool {
	p, glob := strings.CutSuffix(n, "*")
	if !glob {
		return declared[n]
	}
	for d := range declared {
		if strings.HasPrefix(d, p) {
			return true
		}
	}
	return false
}

// NamedTests is the Go tests a row's last line names in backticks: a word
// starting Test or Fuzz, with any /subtest or package prefix left off.
func NamedTests(by string) []string {
	var names []string
	for _, m := range backticks.FindAllStringSubmatch(by, -1) {
		for _, n := range testName.FindAllString(m[1], -1) {
			if n != "Test" && n != "Fuzz" && n != "Test*" && n != "Fuzz*" && !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	return names
}

// Declared is every test func the _test.go files under root declare, read as
// text: no go child runs.
func Declared(root string) (map[string]bool, error) {
	got := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" || n == ".tools" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p) //nolint:gosec // the repo's own tests
		if err != nil {
			return err
		}
		for _, m := range testFunc.FindAllStringSubmatch(string(b), -1) {
			got[m[1]] = true
		}
		return nil
	})
	return got, err
}

// ParseMissing reads a missing-tests list into "B-014 TestIt" keys and reasons.
func ParseMissing(text string) (map[string]string, error) {
	m := map[string]string{}
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		key, reason, ok := strings.Cut(l, ":")
		f := strings.Fields(key)
		if !ok || len(f) != 2 || !idName.MatchString(f[0]) || strings.TrimSpace(reason) == "" {
			return nil, fmt.Errorf("missing-tests.txt: %q is not `B-014 TestIt: reason`", l)
		}
		m[f[0]+" "+f[1]] = strings.TrimSpace(reason)
	}
	return m, nil
}

// CheckTests is one error for each test a row names that is not declared
// and not listed, and one for each listed line that is declared now or that
// no row names.
func CheckTests(rows []Row, declared map[string]bool, listed map[string]string) []error {
	var errs []error
	named := map[string]bool{}
	for _, r := range rows {
		for _, n := range NamedTests(r.By) {
			key := r.ID + " " + n
			named[key] = true
			_, isListed := listed[key]
			switch {
			case exists(declared, n) && isListed:
				errs = append(errs, fmt.Errorf("%s names %s, which a _test.go file declares: take it out of missing-tests.txt", r.ID, n))
			case !exists(declared, n) && !isListed:
				errs = append(errs, fmt.Errorf("%s names %s, which no _test.go file declares (list it in missing-tests.txt with a reason only if it was already gone)", r.ID, n))
			}
		}
	}
	for key := range listed {
		if !named[key] {
			errs = append(errs, fmt.Errorf("missing-tests.txt lists %q, which no row names: take it out", key))
		}
	}
	return errs
}
