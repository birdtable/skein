package repo

// The Orchestrator imports no Host code: no package testdata/packages.tsv gives an Orchestrator
// domain reaches a package it gives a Host domain, in any layer and through any chain of imports,
// test files aside. A Server that imports the Orchestrator then links no machine file's reader, no
// git and no process table.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// orchestratorShared is each kernel package packages.tsv gives a Host domain that an
// Orchestrator package may still reach: shapes the contract takes at step 4, not a role's work.
// The list only shrinks: a name no Orchestrator package reaches any more is taken out.
func orchestratorShared() []string {
	return []string{
		"internal/kernel/access",
		"internal/kernel/fact",
		"internal/kernel/gaterule",
		"internal/kernel/layout",
		"internal/kernel/paths",
		"internal/kernel/redact",
		"internal/kernel/seam",
		"internal/kernel/spec",
		"internal/kernel/spec/floor",
		"internal/kernel/workspace",
	}
}

// orchestratorHostImports is each import, importer to imported, by which an Orchestrator
// package still reaches the machine file, which the walk does not follow. An entry no import
// makes fails, so the list only shrinks.
func orchestratorHostImports() map[string]string {
	return map[string]string{
		"internal/config":    "internal/machine",
		"internal/formation": "internal/machine",
	}
}

// What it costs when this fails: an Orchestrator package imports Host code again, directly or
// through a package between, and a Server built on the Orchestrator links the machine's readers.
func TestTheOrchestratorReachesNoHostCode(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	domains := readPackages(t)
	if !slices.ContainsFunc(slices.Collect(maps.Values(domains)), func(d string) bool { return strings.HasPrefix(d, "ORCH-") }) {
		t.Fatal("packages.tsv gives no package an Orchestrator domain, so this checked nothing")
	}
	for _, f := range orchestratorHostFaults(module, imports, domains, orchestratorShared(), orchestratorHostImports()) {
		t.Error(f)
	}
}

// orchestratorHostFaults is every Host package an Orchestrator package reaches, with the chain
// that reaches it, past the shared kernel packages and the imports still to cut; and each entry of
// those two lists that is no longer needed.
func orchestratorHostFaults(module string, imports map[string][]string, domains map[string]string, shared []string, cuts map[string]string) []string {
	rel := func(p string) string { return strings.TrimPrefix(p, module+"/") }
	host := func(p string) bool { return strings.HasPrefix(domains[p], "HOST-") }
	var faults []string
	reachedShared, madeCut := map[string]bool{}, map[string]bool{}
	for _, from := range slices.Sorted(maps.Keys(imports)) {
		if !strings.HasPrefix(domains[rel(from)], "ORCH-") {
			continue
		}
		via := map[string]string{from: ""}
		queue := []string{from}
		for len(queue) > 0 {
			p := queue[0]
			queue = queue[1:]
			for _, q := range imports[p] {
				if !strings.HasPrefix(q, module+"/") {
					continue
				}
				if cuts[rel(p)] == rel(q) {
					madeCut[rel(p)] = true
					continue
				}
				if _, seen := via[q]; seen {
					continue
				}
				via[q] = p
				switch {
				case slices.Contains(shared, rel(q)):
					reachedShared[rel(q)] = true
				case host(rel(q)):
					faults = append(faults, fmt.Sprintf("%s (%s) reaches %s (%s), Host code: %s", rel(from), domains[rel(from)], rel(q), domains[rel(q)], importChain(via, q, rel)))
					continue
				}
				queue = append(queue, q)
			}
		}
	}
	for _, s := range shared {
		switch {
		case !host(s):
			faults = append(faults, fmt.Sprintf("orchestratorShared holds %s, which packages.tsv gives no Host domain: take it out", s))
		case !reachedShared[s]:
			faults = append(faults, fmt.Sprintf("orchestratorShared holds %s, which no Orchestrator package reaches now: take it out, the list only shrinks", s))
		}
	}
	for _, from := range slices.Sorted(maps.Keys(cuts)) {
		if !madeCut[from] {
			faults = append(faults, fmt.Sprintf("orchestratorHostImports holds %s -> %s, which no Orchestrator package's chain makes now: take it out, the list only shrinks", from, cuts[from]))
		}
	}
	return faults
}

// importChain is the imports from the walk's start to q, as via recorded them.
func importChain(via map[string]string, q string, rel func(string) string) string {
	var out []string
	for p := q; p != ""; p = via[p] {
		out = append(out, rel(p))
	}
	slices.Reverse(out)
	return strings.Join(out, " -> ")
}

// The walk, against planted packages: a Host package reached two imports down is named with its
// chain, a shared kernel package and an import still to cut are passed, and an entry of either
// list that nothing needs is named.
//
// What it costs when this fails: TestTheOrchestratorReachesNoHostCode passes an Orchestrator
// that reaches Host code through a package between, or keeps a list entry nothing uses.
func TestTheOrchestratorWalkFindsHostCodeThroughAChain(t *testing.T) {
	t.Parallel()
	const m = "example.com/skein"
	imports := map[string][]string{
		m + "/internal/plan":          {m + "/internal/config", m + "/internal/kernel/spec", "github.com/x/y"},
		m + "/internal/config":        {m + "/internal/machine", m + "/internal/words"},
		m + "/internal/words":         {m + "/internal/adapters/proc"},
		m + "/internal/machine":       {m + "/internal/adapters/disk"},
		m + "/internal/kernel/spec":   nil,
		m + "/internal/adapters/proc": nil,
		m + "/internal/cli":           {m + "/internal/machine"},
	}
	domains := map[string]string{
		"internal/plan": "ORCH-2", "internal/config": "ORCH-1", "internal/words": "contract",
		"internal/machine": "HOST-6", "internal/adapters/disk": "HOST-11", "internal/adapters/proc": "HOST-11",
		"internal/kernel/spec": "HOST-1", "internal/cli": "CLI-6", "internal/kernel/clock": "CLI-1",
		"internal/kernel/paths": "HOST-1",
	}
	got := orchestratorHostFaults(m, imports, domains,
		[]string{"internal/kernel/spec", "internal/kernel/paths", "internal/kernel/clock"},
		map[string]string{"internal/config": "internal/machine", "internal/formation": "internal/machine"})
	want := []string{
		"internal/config (ORCH-1) reaches internal/adapters/proc (HOST-11), Host code: internal/config -> internal/words -> internal/adapters/proc",
		"internal/plan (ORCH-2) reaches internal/adapters/proc (HOST-11), Host code: internal/plan -> internal/config -> internal/words -> internal/adapters/proc",
		"orchestratorShared holds internal/kernel/paths, which no Orchestrator package reaches now: take it out, the list only shrinks",
		"orchestratorShared holds internal/kernel/clock, which packages.tsv gives no Host domain: take it out",
		"orchestratorHostImports holds internal/formation -> internal/machine, which no Orchestrator package's chain makes now: take it out, the list only shrinks",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
