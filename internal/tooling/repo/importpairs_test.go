package repo

// Each import between two packages of the facts, domain and application layers whose domains
// differ (testdata/packages.tsv) is held to testdata/pairs.tsv: some row of it has the two as a
// direct import, importer to imported, or the pair is one of importsOffTable, a list that only
// shrinks. A package that is no domain's, the contract, the tooling or the wiring, makes no pair.

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// importsOffTable are the pairs of domains that imports carry today and no direct row of the pair
// table has, each with the imports that make it. An entry no import makes any more fails until it
// is taken out, and none is added.
func importsOffTable() map[string]string {
	return map[string]string{
		"HOST-1 -> ORCH-1":  "app/doctor/hostfacts imports config; app/doctor/worktrees imports domain/roster; app/doctor/worktrees imports formation; registry imports formation",
		"HOST-11 -> HOST-9": "app/edges imports facts/spool",
		"HOST-11 -> ORCH-1": "facts/runlog imports formation",
		"HOST-15 -> ORCH-1": "app/waitfor imports formation; talk imports formation",
		"HOST-2 -> HOST-1":  "app/prune imports registry",
		"HOST-2 -> HOST-7":  "app/lifecycle imports domain/guard; app/lifecycle imports domain/guard/contract",
		"HOST-2 -> ORCH-1":  "app/lifecycle imports config; app/lifecycle imports domain/roster; app/lifecycle imports facts/configrecord; app/lifecycle imports facts/roster/read; app/lifecycle imports formation; app/prune imports formation",
		"HOST-3 -> HOST-2":  "app/observe imports app/bound",
		"HOST-3 -> HOST-7":  "app/observe imports domain/guard",
		"HOST-3 -> HOST-9":  "app/observe imports facts/ledger; app/observe imports facts/spool",
		"HOST-4 -> HOST-7":  "jobs imports domain/gate",
		"HOST-4 -> HOST-9":  "app/jobtake imports facts/ledger",
		"HOST-6 -> HOST-1":  "app/doctor/holds imports app/doctor",
		"HOST-6 -> ORCH-1":  "app/doctor/holds imports domain/roster; phase imports formation",
		"HOST-7 -> HOST-15": "app/hooks imports talk",
		"HOST-7 -> HOST-2":  "app/hooks imports app/bound; app/hooks imports standdown",
		"HOST-7 -> HOST-8":  "app/hooks imports facts/inbox; app/hooks imports facts/sentlog",
		"HOST-7 -> ORCH-1":  "app/hooks imports config; app/hooks imports domain/roster; app/hooks imports facts/roster/read; app/hooks imports formation; app/hooks/teamhooks imports facts/roster/read",
		"HOST-7 -> ORCH-2":  "app/hooks imports plan",
		"HOST-8 -> HOST-9":  "app/lifecycle/hooknotice imports facts/ledger",
		"HOST-8 -> ORCH-1":  "app/lifecycle/hooknotice imports formation",
		"HOST-9 -> HOST-4":  "app/forgecalls imports domain/hourshare",
		"HOST-9 -> ORCH-7":  "app/forgecalls imports index",
		"ORCH-1 -> HOST-1":  "app/owners imports registry",
		"ORCH-1 -> HOST-7":  "formation imports domain/gate; formation imports domain/gate/tags",
		"ORCH-2 -> HOST-2":  "engine/orchestrator/loop imports app/lifecycle; plan imports app/bound",
		"ORCH-2 -> HOST-3":  "plan imports domain/state; plan imports domain/state/contract",
		"ORCH-2 -> HOST-4":  "plan imports jobs",
		"ORCH-2 -> HOST-7":  "plan imports domain/guard; plan imports domain/guard/contract",
		"ORCH-2 -> HOST-8":  "engine/orchestrator/loop imports facts/inbox; plan imports app/lifecycle/hooknotice",
		"ORCH-2 -> HOST-9":  "engine/orchestrator/loop imports facts/spool; plan imports facts/ledger",
		"ORCH-5 -> HOST-8":  "app/outchain imports facts/inbox",
		"ORCH-5 -> HOST-9":  "app/outchain imports facts/ledger",
		"ORCH-6 -> HOST-15": "watch imports facts/waits",
		"ORCH-6 -> HOST-3":  "report imports domain/state; report imports domain/state/contract; watch imports domain/state; watch imports domain/state/contract",
		"ORCH-6 -> HOST-8":  "watch imports facts/inbox",
		"ORCH-6 -> HOST-9":  "report imports facts/spool; watch imports facts/spool",
		"ORCH-6 -> ORCH-2":  "watch imports plan",
		"ORCH-7 -> HOST-1":  "view/read imports registry",
		"ORCH-7 -> HOST-11": "view/read imports facts/runlog",
		"ORCH-7 -> HOST-2":  "view/read imports app/bound",
		"ORCH-7 -> HOST-3":  "view/read imports app/observe; view/read imports domain/state; view/read imports domain/state/contract",
		"ORCH-7 -> HOST-6":  "view/read imports phase",
		"ORCH-7 -> HOST-7":  "view/read imports domain/guard",
		"ORCH-7 -> HOST-9":  "view/read imports facts/ledger; view/read imports facts/spool",
		"ORCH-7 -> ORCH-1":  "view/read imports config; view/read imports formation",
		"ORCH-7 -> ORCH-2":  "view/read imports plan",
		"ORCH-8 -> ORCH-2":  "domain/attribution/apportion imports domain/attribution/contract; domain/attribution/cause imports domain/attribution/contract",
	}
}

// crossDomain is each pair of domains, "HOST-8 -> ORCH-1", that an import between two packages of
// L2 to L4 makes, with the imports that make it.
func crossDomain(module string, imports map[string][]string, places map[string]place, domains map[string]string) map[string][]string {
	inner := func(rel string) bool {
		p, ok, _ := placeOf(rel, places)
		return ok && p.layer >= facts && p.layer <= app
	}
	out := map[string][]string{}
	for pkg, deps := range imports {
		rel := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")
		if !inner(rel) {
			continue
		}
		for _, d := range deps {
			to, ok := strings.CutPrefix(d, module+"/")
			if !ok || !inner(to) {
				continue
			}
			from, into := domains[rel], domains[to]
			if from == into || !catalogueID.MatchString(from) || !catalogueID.MatchString(into) {
				continue
			}
			k := from + " -> " + into
			out[k] = append(out[k], rel+" imports "+to)
		}
	}
	for _, v := range out {
		slices.Sort(v)
	}
	return out
}

// pairImportFaults are the pairs in found that no direct row has and known does not hold, and each
// entry of known that is now a direct row, says nothing, or no import makes.
func pairImportFaults(rows []dependency, found map[string][]string, known map[string]string) []string {
	direct := map[string]bool{}
	for _, d := range rows {
		if d.via == "direct" {
			direct[d.importer+" -> "+d.imported] = true
		}
	}
	var out []string
	for k, why := range found {
		if _, kept := known[k]; !direct[k] && !kept {
			out = append(out, fmt.Sprintf("%s is no direct import of testdata/pairs.tsv: %s", k, strings.Join(why, "; ")))
		}
	}
	for k, why := range known {
		switch _, made := found[k]; {
		case !made:
			out = append(out, fmt.Sprintf("importsOffTable holds %s, which no import makes now: take it out, the list only shrinks", k))
		case direct[k]:
			out = append(out, fmt.Sprintf("importsOffTable holds %s, which testdata/pairs.tsv has as a direct import: take it out", k))
		case strings.TrimSpace(why) == "":
			out = append(out, fmt.Sprintf("importsOffTable %s says nothing: write the imports that make it", k))
		}
	}
	slices.Sort(out)
	return out
}

// What it costs when this fails: a domain reaches into another by a Go import the table never
// drew, and the boundary is one the code has already crossed.
func TestImportsEqualThePairTable(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	rows, faults := parseDependencies(readRepoFile(t, "internal/tooling/repo/testdata/pairs.tsv"), domainIDs(readCatalogue(t)))
	if len(faults) > 0 {
		t.Fatalf("the pairs could not be read: %s", strings.Join(faults, "; "))
	}
	found := crossDomain(module, imports, legacy, readPackages(t))
	if len(found) == 0 {
		t.Fatal("no import crosses a domain, so this checked nothing")
	}
	for _, f := range pairImportFaults(rows, found, importsOffTable()) {
		t.Error(f)
	}
}

// The check, against planted packages: an import the other way round from the table's, a pair the
// table has but not as an import, and each entry of the list that may not stay.
func TestThePairTestFindsAnImportOffTheTable(t *testing.T) {
	t.Parallel()
	const m = "example.com/skein"
	imports := map[string][]string{
		m + "/internal/domain/guard":   {m + "/internal/domain/account", m + "/internal/app/plan"},
		m + "/internal/domain/account": {m + "/internal/app/plan", m + "/internal/domain/words"},
		m + "/internal/app/view":       {m + "/internal/facts/index"},
	}
	domains := map[string]string{
		"internal/domain/guard": "HOST-7", "internal/domain/account": "HOST-5", "internal/app/plan": "ORCH-2",
		"internal/app/view": "HOST-12", "internal/facts/index": "ORCH-7", "internal/domain/words": "contract",
	}
	rows := []dependency{
		{via: "direct", importer: "HOST-7", imported: "HOST-5"},
		{via: "contract", importer: "HOST-12", imported: "ORCH-7"},
	}
	got := pairImportFaults(rows, crossDomain(m, imports, nil, domains), map[string]string{
		"HOST-7 -> ORCH-2": " ", "HOST-7 -> HOST-5": "drawn", "ORCH-1 -> HOST-5": "gone",
	})
	want := []string{
		"HOST-12 -> ORCH-7 is no direct import of testdata/pairs.tsv: internal/app/view imports internal/facts/index",
		"HOST-5 -> ORCH-2 is no direct import of testdata/pairs.tsv: internal/domain/account imports internal/app/plan",
		"importsOffTable HOST-7 -> ORCH-2 says nothing: write the imports that make it",
		"importsOffTable holds HOST-7 -> HOST-5, which testdata/pairs.tsv has as a direct import: take it out",
		"importsOffTable holds ORCH-1 -> HOST-5, which no import makes now: take it out, the list only shrinks",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
