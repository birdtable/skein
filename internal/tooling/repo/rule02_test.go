package repo

// Hard rule 2 (7.7): the core does not depend on its additions. Nothing under
// internal/domain, internal/facts or internal/kernel imports a package on
// testdata/additions.txt (or one below it): the incident, export, experiment
// and report applications, and the surfaces. The layers check says the
// direction; the list says which packages are additions, so a new addition
// cannot be taken for core.

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 2, Name: "the core imports no addition", Holds: rule02Holds, Planted: rule02Planted})
}

// coreRoots are the packages the rule guards: a package at or below one.
var coreRoots = []string{"internal/domain", "internal/facts", "internal/kernel"}

// readAdditions reads the list: a package a line, then its domain; blank
// lines and # lines are skipped. A line without a domain is a fault, so a
// package is never listed without saying whose it is.
func readAdditions(path string) (pkgs []string, faults []string) {
	f, err := os.Open(path)
	if err != nil {
		return nil, []string{fmt.Sprintf("the additions list cannot be read: %v", err)}
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			faults = append(faults, fmt.Sprintf("%s:%d wants a package and its domain, got %q", path, n, line))
			continue
		}
		pkgs = append(pkgs, fields[0])
	}
	if err := sc.Err(); err != nil {
		faults = append(faults, fmt.Sprintf("the additions list cannot be read: %v", err))
	}
	if len(pkgs) == 0 && len(faults) == 0 {
		faults = append(faults, path+" lists no package, so the rule holds nothing")
	}
	return pkgs, faults
}

func under(pkg, root string) bool { return pkg == root || strings.HasPrefix(pkg, root+"/") }

// rule02Faults is what imports (path to its non-test imports) breaks of rule
// 2 against the additions: each import from a core package of an addition.
func rule02Faults(module string, imports map[string][]string, additions []string) []string {
	rel := func(p string) string { return strings.TrimPrefix(strings.TrimPrefix(p, module), "/") }
	var out []string
	for pkg, deps := range imports {
		from := rel(pkg)
		if !slices.ContainsFunc(coreRoots, func(r string) bool { return under(from, r) }) {
			continue
		}
		for _, d := range deps {
			if !strings.HasPrefix(d, module+"/") {
				continue
			}
			to := rel(d)
			if i := slices.IndexFunc(additions, func(a string) bool { return under(to, a) }); i >= 0 {
				out = append(out, fmt.Sprintf("%s imports %s, an addition (%s): the core does not depend on its additions (7.7 rule 2)", from, to, additions[i]))
			}
		}
	}
	slices.Sort(out)
	return out
}

// rule02Holds is rule 2 over the real tree and the list.
func rule02Holds(t *testing.T) []string {
	additions, faults := readAdditions(filepath.Join("testdata", "additions.txt"))
	module, imports := goImports(t)
	return slices.Concat(faults, rule02Faults(module, imports, additions))
}

// rule02Planted is rule 2 over a module in which the inbox imports the report
// and the kernel imports a surface, beside an import of the core by an
// addition, which is the right way round.
func rule02Planted(*testing.T) []string {
	const m = "example.com/skein"
	return rule02Faults(m, map[string][]string{
		m + "/internal/facts/inbox":  {m + "/internal/app/report", m + "/internal/kernel/spec"},
		m + "/internal/kernel/clock": {m + "/internal/surfaces/api", "time"},
		m + "/internal/app/report":   {m + "/internal/facts/inbox"},
		m + "/internal/domain/state": {m + "/internal/kernel/spec"},
	}, []string{"internal/app/report", "internal/surfaces"})
}

// no domain, facts or kernel package imports a package on the
// additions list, and its check reds the inbox importing the report and the
// kernel importing a surface, naming both, while an addition's import of the
// core passes.
//
// What it costs when this fails: the core needs an optional feature to build,
// so a project that never turns incidents or export on still carries them, and
// the feature cannot be removed without breaking what was there first.
func TestRule02(t *testing.T) {
	for _, f := range rule02Holds(t) {
		t.Error(f)
	}
	want := []string{
		"internal/facts/inbox imports internal/app/report, an addition (internal/app/report): the core does not depend on its additions (7.7 rule 2)",
		"internal/kernel/clock imports internal/surfaces/api, an addition (internal/surfaces): the core does not depend on its additions (7.7 rule 2)",
	}
	if got := rule02Planted(t); !slices.Equal(got, want) {
		t.Errorf("found:\n%q\nwant:\n%q", got, want)
	}
	if pkgs, _ := readAdditions(filepath.Join("testdata", "additions.txt")); len(pkgs) < 5 {
		t.Errorf("the list holds %d packages, want the four applications and the surfaces", len(pkgs))
	}
}
