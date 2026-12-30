package repo

import (
	"slices"
	"strings"
	"testing"
)

// isContract is whether rel, a package path below the module, declares a
// contract: kernel/spec and every package beneath it, or a package named
// contract anywhere in the tree.
func isContract(rel string) bool {
	return rel == "internal/kernel/spec" || strings.HasPrefix(rel, "internal/kernel/spec/") ||
		strings.HasSuffix(rel, "/contract")
}

// isStandard is whether an import path is the standard library's: its
// first element has no dot, as go reads a path with no host.
func isStandard(imp string) bool {
	first, _, _ := strings.Cut(imp, "/")
	return !strings.Contains(first, ".")
}

// contractFaults reads imports, every package of module with its non-test
// imports, and returns the contract packages it checked and each import of
// one that is not the standard library, the kernel or another contract.
// A contract may import another contract: both are L0, and the rule this
// holds is that no adapter, domain or application package is reached from
// a port.
func contractFaults(module string, imports map[string][]string) (checked, faults []string) {
	for p, deps := range imports {
		rel, ok := strings.CutPrefix(p, module+"/")
		if !ok || !isContract(rel) {
			continue
		}
		checked = append(checked, rel)
		for _, d := range deps {
			if isStandard(d) {
				continue
			}
			drel, own := strings.CutPrefix(d, module+"/")
			if own && (strings.HasPrefix(drel, "internal/kernel/") || isContract(drel)) {
				continue
			}
			faults = append(faults, rel+" imports "+strings.TrimPrefix(d, module+"/")+": a contract imports only the kernel, the standard library and other contracts")
		}
	}
	slices.Sort(checked)
	slices.Sort(faults)
	return checked, faults
}

// Every contract is at L0: a port in kernel/spec, or a package named
// contract that declares one, imports only internal/kernel/*, the standard
// library and other contracts (v0.5-X-085). The layer
// rules hold imports in general; this names the L0 rule for a contract, so
// a port that grows an adapter import is red here even when its edge is
// baselined elsewhere. It logs the packages it checked.
//
// What it costs when this fails: a port links an adapter, so every package
// that takes the port links the adapter too, and the fake that stands in
// for it in tests no longer stands in alone.
func TestContractsImportOnlyKernel(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	checked, faults := contractFaults(module, imports)
	if !slices.Contains(checked, "internal/kernel/spec") {
		t.Fatalf("go list found no internal/kernel/spec, so there is no contract to hold; checked %v", checked)
	}
	t.Logf("%d contract packages checked: %s", len(checked), strings.Join(checked, ", "))
	for _, f := range faults {
		t.Error(f)
	}
}

// The check against a planted tree: kernel/spec importing an adapter is
// named, a contract importing a domain package is named, and a contract
// importing the kernel, another contract or the standard library passes.
func TestContractFaultsNameAnAdapterImport(t *testing.T) {
	t.Parallel()
	m := "example.com/acme"
	imports := map[string][]string{
		m + "/internal/kernel/spec":            {"context", m + "/internal/kernel/names", m + "/internal/adapters/launcher/tmux"},
		m + "/internal/domain/state/contract":  {"time", m + "/internal/kernel/spec"},
		m + "/internal/app/observe/contract":   {m + "/internal/domain/state/contract"},
		m + "/internal/domain/guard/contract":  {m + "/internal/domain/guard", "github.com/some/lib"},
		m + "/internal/adapters/launcher/tmux": {m + "/internal/kernel/spec", "os/exec"},
	}
	checked, faults := contractFaults(m, imports)
	wantChecked := []string{"internal/app/observe/contract", "internal/domain/guard/contract", "internal/domain/state/contract", "internal/kernel/spec"}
	if !slices.Equal(checked, wantChecked) {
		t.Errorf("checked %v, want %v", checked, wantChecked)
	}
	want := []string{
		"internal/domain/guard/contract imports github.com/some/lib: a contract imports only the kernel, the standard library and other contracts",
		"internal/domain/guard/contract imports internal/domain/guard: a contract imports only the kernel, the standard library and other contracts",
		"internal/kernel/spec imports internal/adapters/launcher/tmux: a contract imports only the kernel, the standard library and other contracts",
	}
	if !slices.Equal(faults, want) {
		t.Errorf("faults:\n%s\nwant:\n%s", strings.Join(faults, "\n"), strings.Join(want, "\n"))
	}
}
