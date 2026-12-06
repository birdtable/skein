package repo

// Ruling 55: additions are removable. The core (app/observe, lifecycle, apply,
// watch, jobs, query and everything they import) must build with every
// addition package deleted, so nothing in the import closure of a core package
// is a package on testdata/additions.txt, or one below it. Hard rule 2 holds
// the core roots domain, facts and kernel; this holds the application packages
// above them, through every package they reach.

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// coreApps are the packages the closure starts from. One that does not exist
// (apply, watch and query as app packages) is listed all the same; the older
// homes of the same work (plan, watch, jobs) are listed beside them.
var coreApps = []string{
	"internal/app/observe", "internal/app/lifecycle", "internal/app/apply", "internal/app/watch", "internal/app/jobs", "internal/app/query",
	"internal/plan", "internal/watch", "internal/jobs",
}

// ruling55Faults is what imports (path to its non-test imports) breaks of
// ruling 55: each addition in the closure of a core package, with the chain of
// imports that reaches it.
func ruling55Faults(module string, imports map[string][]string, additions []string) []string {
	rel := func(p string) string { return strings.TrimPrefix(strings.TrimPrefix(p, module), "/") }
	isAddition := func(p string) string {
		if i := slices.IndexFunc(additions, func(a string) bool { return under(p, a) }); i >= 0 {
			return additions[i]
		}
		return ""
	}
	var out []string
	for pkg := range imports {
		from := rel(pkg)
		if !slices.ContainsFunc(coreApps, func(r string) bool { return under(from, r) }) {
			continue
		}
		// breadth first, so the chain named is the shortest
		parent := map[string]string{pkg: ""}
		queue := []string{pkg}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, d := range imports[cur] {
				if !strings.HasPrefix(d, module+"/") {
					continue
				}
				if _, seen := parent[d]; seen {
					continue
				}
				parent[d] = cur
				if a := isAddition(rel(d)); a != "" {
					chain := []string{rel(d)}
					for p := cur; p != ""; p = parent[p] {
						chain = append(chain, rel(p))
					}
					slices.Reverse(chain)
					out = append(out, fmt.Sprintf("%s reaches %s, an addition (%s), by %s: the core builds with every addition deleted (ruling 55)", from, rel(d), a, strings.Join(chain, " -> ")))
					continue
				}
				queue = append(queue, d)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ruling55Planted is ruling 55 over a module in which the observer imports the
// report, the lifecycle reaches a surface through a helper, and the report
// imports the observer, which is the right way round.
func ruling55Planted() []string {
	const m = "example.com/skein"
	return ruling55Faults(m, map[string][]string{
		m + "/internal/app/observe":   {m + "/internal/app/report", m + "/internal/kernel/spec"},
		m + "/internal/app/lifecycle": {m + "/internal/helper"},
		m + "/internal/helper":        {m + "/internal/surfaces/api"},
		m + "/internal/app/report":    {m + "/internal/app/observe"},
		m + "/internal/surfaces/api":  {},
	}, []string{"internal/app/report", "internal/surfaces"})
}

// no package in the import closure of the core's application
// packages is an addition, and the check reds the observer importing the
// report and the lifecycle reaching a surface through a helper, naming the
// chain of each, while an addition's import of the core passes.
//
// What it costs when this fails: the core needs an addition to build, so a
// project that turns none on still carries them and none can be removed
// (ruling 55).
func TestRuling55CoreImportsNoAddition(t *testing.T) {
	additions, faults := readAdditions(filepath.Join("testdata", "additions.txt"))
	module, imports := goImports(t)
	for _, f := range slices.Concat(faults, ruling55Faults(module, imports, additions)) {
		t.Error(f)
	}
	for _, need := range []string{"internal/app/observe", "internal/app/lifecycle"} {
		if _, ok := imports[module+"/"+need]; !ok {
			t.Errorf("%s is not a package, so the closure starts from nothing", need)
		}
	}
	want := []string{
		"internal/app/lifecycle reaches internal/surfaces/api, an addition (internal/surfaces), by internal/app/lifecycle -> internal/helper -> internal/surfaces/api: the core builds with every addition deleted (ruling 55)",
		"internal/app/observe reaches internal/app/report, an addition (internal/app/report), by internal/app/observe -> internal/app/report: the core builds with every addition deleted (ruling 55)",
	}
	if got := ruling55Planted(); !slices.Equal(got, want) {
		t.Errorf("found:\n%q\nwant:\n%q", got, want)
	}
}
