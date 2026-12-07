package repo

// Policy and level (internal/domain/authority, the roster domain and what resolves a roster) knows
// only the earned level it is handed. check (L4) reads that level from the cost views and hands it
// over as a value, so policy imports nothing of cost and budgets, nor of the record or the view it
// is read from. Each side is its folders below the module, a folder with every package under it;
// the imports are goImports', read from the one walk of the tree.

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"testing"
)

// policyFolders is what is policy and level.
func policyFolders() []string {
	return []string{
		"internal/app/owners", "internal/config", "internal/domain/attribution/contract",
		"internal/domain/attribution/internal/outcome", "internal/domain/attribution/internal/runs",
		"internal/domain/authority", "internal/domain/phase", "internal/domain/roster",
		"internal/facts/configrecord", "internal/facts/roster", "internal/formation", "internal/machine",
		"internal/phase", "internal/registry",
	}
}

// unknownToPolicy is what policy may not reach, each folder with what it is.
func unknownToPolicy() map[string]string {
	return map[string]string{
		"internal/adapters/anchor": "the record", "internal/app/edges": "the record",
		"internal/app/jobtake": "the record", "internal/app/runrecord": "the record",
		"internal/engine/store": "the record", "internal/facts/clirun": "the record",
		"internal/facts/ledger": "the record", "internal/facts/spool": "the record",
		"internal/index": "the record", "internal/tooling/acceptance/noloss": "the record",
		"internal/tooling/differential": "the record", "schema": "the record",

		"internal/adapters/export/otlp": "cost and budgets", "internal/app/usage": "cost and budgets",
		"internal/domain/attribution/internal/apportion": "cost and budgets",
		"internal/domain/attribution/internal/cause":     "cost and budgets",
		"internal/domain/attribution/internal/tokens":    "cost and budgets",
		"internal/domain/budget":                         "cost and budgets",

		"internal/app/query/shape": "the view", "internal/surfaces/api/write": "the view",
		"internal/surfaces/tui": "the view", "internal/surfaces/view": "the view",
		"internal/view": "the view",
	}
}

// folderOf is the folder of folders that rel is or is under, the longest if several, "" for none.
func folderOf(rel string, folders []string) string {
	found := ""
	for _, f := range folders {
		if (rel == f || strings.HasPrefix(rel, f+"/")) && len(f) > len(found) {
			found = f
		}
	}
	return found
}

// policyFaults is every policy package that reaches a folder of unknownToPolicy, by an import of
// its own or through others, each named with the chain of imports that gets there. imports is
// goImports' map, full paths.
func policyFaults(module string, imports map[string][]string) []string {
	rel := func(p string) string { return strings.TrimPrefix(p, module+"/") }
	unknown := slices.Collect(maps.Keys(unknownToPolicy()))
	var faults []string
	for pkg := range imports {
		if folderOf(rel(pkg), policyFolders()) == "" {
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
				if f := folderOf(rel(imp), unknown); f != "" {
					chain := []string{rel(imp)}
					for q := p; q != ""; q = via[q] {
						chain = append(chain, rel(q))
					}
					slices.Reverse(chain)
					faults = append(faults, fmt.Sprintf("%s (policy) reaches %s (%s): %s",
						rel(pkg), rel(imp), unknownToPolicy()[f], strings.Join(chain, " -> ")))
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
	// a folder that holds no package would be checked not at all
	have := map[string]bool{}
	for pkg := range imports {
		rel := strings.TrimPrefix(pkg, module+"/")
		have[folderOf(rel, policyFolders())] = true
		have[folderOf(rel, slices.Collect(maps.Keys(unknownToPolicy())))] = true
	}
	for _, f := range slices.Concat(policyFolders(), slices.Sorted(maps.Keys(unknownToPolicy()))) {
		if !have[f] {
			t.Errorf("%s holds no package: take it out or name where it went", f)
		}
	}
	for _, f := range policyFaults(module, imports) {
		t.Error(f + ": policy takes the earned level as a value from check")
	}
}

// The check itself, over a module made up here, so each way in is seen to fire and a clean one is
// seen to pass.
func TestPolicyFaultsNamesEachWayIntoTheRecordTheCostAndTheView(t *testing.T) {
	t.Parallel()
	imports := map[string][]string{
		"m/internal/domain/authority": {"fmt", "m/internal/kernel/paths", "m/internal/facts/ledger/heads"},
		"m/internal/domain/roster":    {"m/internal/config"},
		"m/internal/config":           {"m/internal/kernel/paths", "m/internal/app/query/shape"},
		"m/internal/kernel/paths":     {"os"},
		// L4 reads the cost and hands policy the level: allowed, it is not policy
		"m/internal/app/check": {"m/internal/domain/budget", "m/internal/domain/authority"},
	}
	all := strings.Join(policyFaults("m", imports), "\n")
	for _, want := range []string{
		"internal/domain/authority (policy) reaches internal/facts/ledger/heads (the record): internal/domain/authority -> internal/facts/ledger/heads",
		"internal/config (policy) reaches internal/app/query/shape (the view): internal/config -> internal/app/query/shape",
		"internal/domain/roster (policy) reaches internal/app/query/shape (the view): internal/domain/roster -> internal/config -> internal/app/query/shape",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no fault says %q; the faults:\n%s", want, all)
		}
	}
	if strings.Contains(all, "internal/app/check") {
		t.Errorf("check is L4, not policy, and may read the cost:\n%s", all)
	}

	imports["m/internal/domain/authority"] = []string{"m/internal/domain/budget"}
	if all := strings.Join(policyFaults("m", imports), "\n"); !strings.Contains(all, "internal/domain/authority (policy) reaches internal/domain/budget (cost and budgets)") {
		t.Errorf("authority importing the budget is not named:\n%s", all)
	}

	clean := map[string][]string{
		"m/internal/domain/authority": {"m/internal/kernel/paths"},
		"m/internal/kernel/paths":     nil,
	}
	if got := policyFaults("m", clean); len(got) != 0 {
		t.Errorf("a policy that reaches only what is shared is faulted: %v", got)
	}
}
