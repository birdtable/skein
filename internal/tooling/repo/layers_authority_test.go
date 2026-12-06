package repo

// D2, policy and level (internal/domain/authority, the roster
// domain), knows only the earned level it is handed. check (L4) reads that level from D12's views
// and hands it to D2 as a value, so D2 imports nothing of D12, cost and budgets, nor of the
// record (D10) or the view (D15) it is read from (#1938). The domains are the domain map's
// (domain_test.go), so the rule holds for whatever path a package takes once its line is
// written, and the imports are goImports', read from the one walk of the tree.

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// d2Unknown is the domains D2 may not reach, each with what it is.
func d2Unknown() map[string]string {
	return map[string]string{
		"D10": "the record",
		"D12": "cost and budgets",
		"D15": "the view",
	}
}

// d2Faults is every D2 package that reaches a package of d2Unknown's domains, by an import of
// its own or through others, each named with the chain of imports that gets there. imports is
// goImports' map, full paths; domains is the domain map, paths below module.
func d2Faults(module string, imports map[string][]string, domains map[string]string) []string {
	rel := func(p string) string { return strings.TrimPrefix(p, module+"/") }
	unknown := d2Unknown()
	var faults []string
	for pkg := range imports {
		if domains[rel(pkg)] != "D2" {
			continue
		}
		// a walk of what pkg reaches, each package once, keeping how it was reached
		via := map[string]string{pkg: ""}
		queue := []string{pkg}
		for len(queue) > 0 {
			p := queue[0]
			queue = queue[1:]
			for _, imp := range imports[p] {
				if _, seen := via[imp]; seen || !strings.HasPrefix(imp, module+"/") {
					continue
				}
				via[imp] = p
				if what, bad := unknown[domains[rel(imp)]]; bad {
					chain := []string{rel(imp)}
					for q := p; q != ""; q = via[q] {
						chain = append(chain, rel(q))
					}
					slices.Reverse(chain)
					faults = append(faults, fmt.Sprintf("%s (D2) reaches %s, %s (%s): %s",
						rel(pkg), rel(imp), domains[rel(imp)], what, strings.Join(chain, " -> ")))
					continue
				}
				queue = append(queue, imp)
			}
		}
	}
	sort.Strings(faults)
	return faults
}

func TestPolicyAndLevelImportNothingOfTheRecordTheCostOrTheView(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	domains, bad := readDomains(filepath.Join("testdata", "domain"))
	if len(bad) > 0 {
		t.Fatalf("the domain map is not whole (TestEveryPackageHasOneDomain names it):\n%s", strings.Join(bad, "\n"))
	}
	if domains["internal/domain/authority"] != "D2" {
		t.Fatalf("internal/domain/authority is not D2 in the domain map, so this would check it not at all")
	}
	for _, f := range d2Faults(module, imports, domains) {
		t.Error(f + ": D2 takes the earned level as a value from check")
	}
}

// The check itself, over a module made up here, so each way in is seen to fire and a clean
// one is seen to pass.
func TestD2FaultsNamesEachWayIntoTheRecordTheCostAndTheView(t *testing.T) {
	t.Parallel()
	domains := map[string]string{
		"internal/domain/authority": "D2", "internal/domain/roster": "D2", "internal/config": "D2",
		"internal/kernel/paths": "X", "internal/facts/record": "D10", "internal/domain/budget": "D12",
		"internal/app/query/shape": "D15", "internal/app/check": "X",
	}
	imports := map[string][]string{
		"m/internal/domain/authority": {"fmt", "m/internal/kernel/paths", "m/internal/facts/record"},
		"m/internal/domain/roster":    {"m/internal/config"},
		"m/internal/config":           {"m/internal/kernel/paths", "m/internal/app/query/shape"},
		"m/internal/kernel/paths":     {"os"},
		"m/internal/facts/record":     nil,
		"m/internal/domain/budget":    nil,
		"m/internal/app/query/shape":  nil,
		// L4 reads D12 and hands D2 the level: allowed, it is not D2
		"m/internal/app/check": {"m/internal/domain/budget", "m/internal/domain/authority"},
	}
	all := strings.Join(d2Faults("m", imports, domains), "\n")
	for _, want := range []string{
		"internal/domain/authority (D2) reaches internal/facts/record, D10 (the record): internal/domain/authority -> internal/facts/record",
		"internal/config (D2) reaches internal/app/query/shape, D15 (the view): internal/config -> internal/app/query/shape",
		"internal/domain/roster (D2) reaches internal/app/query/shape, D15 (the view): internal/domain/roster -> internal/config -> internal/app/query/shape",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no fault says %q; the faults:\n%s", want, all)
		}
	}
	if strings.Contains(all, "internal/app/check") {
		t.Errorf("check is L4, not D2, and may read D12:\n%s", all)
	}

	imports["m/internal/domain/authority"] = []string{"m/internal/domain/budget"}
	if all := strings.Join(d2Faults("m", imports, domains), "\n"); !strings.Contains(all, "internal/domain/authority (D2) reaches internal/domain/budget, D12 (cost and budgets)") {
		t.Errorf("authority importing the budget is not named:\n%s", all)
	}

	clean := map[string][]string{
		"m/internal/domain/authority": {"m/internal/kernel/paths"},
		"m/internal/kernel/paths":     nil,
	}
	if got := d2Faults("m", clean, domains); len(got) != 0 {
		t.Errorf("a D2 that reaches only X is faulted: %v", got)
	}
}
