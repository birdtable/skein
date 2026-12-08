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
		"HOST-1 -> ORCH-1":  "app/doctor/holds imports domain/roster; app/doctor/hostfacts imports config; app/doctor/worktrees imports domain/roster; app/doctor/worktrees imports formation; registry imports formation",
		"HOST-11 -> ORCH-1": "facts/runlog imports formation",
		"HOST-15 -> ORCH-1": "app/waitfor imports formation; talk imports formation",
		"HOST-2 -> HOST-7":  "app/lifecycle imports domain/guard",
		"HOST-2 -> ORCH-1":  "app/lifecycle imports config; app/lifecycle imports domain/roster; app/lifecycle imports facts/configrecord; app/lifecycle imports facts/roster/read; app/lifecycle imports formation; app/prune imports formation",
		"HOST-3 -> HOST-9":  "app/agentrows imports facts/spool; app/observe imports facts/ledger; app/observe imports facts/spool",
		"HOST-4 -> HOST-7":  "jobs imports domain/gate",
		"HOST-4 -> HOST-9":  "app/jobtake imports facts/ledger",
		"HOST-6 -> ORCH-1":  "phase imports formation",
		"HOST-7 -> HOST-15": "app/hooks imports talk",
		"HOST-7 -> HOST-2":  "app/hooks imports app/bound; app/hooks imports standdown",
		"HOST-7 -> HOST-8":  "app/hooks imports facts/inbox",
		"HOST-7 -> ORCH-1":  "app/hooks imports config; app/hooks imports domain/roster; app/hooks imports facts/roster/read; app/hooks imports formation; app/hooks/teamhooks imports facts/roster/read",
		"HOST-7 -> ORCH-2":  "app/hooks imports plan",
		"HOST-8 -> HOST-9":  "app/lifecycle/hooknotice imports facts/ledger",
		"HOST-8 -> ORCH-1":  "app/lifecycle/hooknotice imports formation",
		"HOST-9 -> HOST-4":  "app/forgecalls imports domain/hourshare",
		"ORCH-2 -> HOST-3":  "plan imports domain/state",
		"ORCH-2 -> HOST-4":  "plan imports jobs",
		"ORCH-2 -> HOST-7":  "plan imports domain/guard",
		"ORCH-2 -> HOST-9":  "plan imports facts/ledger",
		"ORCH-7 -> HOST-3":  "view/read imports app/observe; view/read imports domain/state",
		"ORCH-7 -> HOST-7":  "view/read imports domain/guard",
		"ORCH-7 -> HOST-9":  "view/read imports facts/ledger; view/read imports facts/spool",
		"ORCH-7 -> ORCH-1":  "engine/orchestrator/anchoring imports formation; view/read imports config; view/read imports formation",
		"ORCH-7 -> ORCH-2":  "view/read imports plan",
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

// pairImportFaults are the pairs in found that no direct row has and known does not hold, each
// entry of known that is now a direct row, says nothing, or no import makes, and, for an entry
// that stays, each import that makes its pair and it does not list and each it lists that no
// import makes now: the list holds each import, so a new one is not hidden behind its pair.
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
		default:
			out = append(out, clauseFaults(k, why, found[k])...)
		}
	}
	slices.Sort(out)
	return out
}

// clauseFaults are the imports in made that why, an entry of importsOffTable for the pair k, does
// not list, and those it lists that are not in made. Both name packages without "internal/".
func clauseFaults(k, why string, made []string) []string {
	short := func(c string) string {
		from, to, _ := strings.Cut(strings.TrimSpace(c), " imports ")
		return strings.TrimPrefix(from, "internal/") + " imports " + strings.TrimPrefix(to, "internal/")
	}
	listed := map[string]bool{}
	for c := range strings.SplitSeq(why, ";") {
		listed[short(c)] = true
	}
	var out []string
	for _, c := range made {
		c = short(c)
		if !listed[c] {
			out = append(out, fmt.Sprintf("importsOffTable %s does not list %s: an import off the table is not added", k, c))
		}
		delete(listed, c)
	}
	for c := range listed {
		out = append(out, fmt.Sprintf("importsOffTable %s lists %s, which no import makes now: take it out, the list only shrinks", k, c))
	}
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
// table has but not as an import, each entry of the list that may not stay, and an entry whose
// pair a new import makes, beside one it lists that is gone.
func TestThePairTestFindsAnImportOffTheTable(t *testing.T) {
	t.Parallel()
	const m = "example.com/skein"
	imports := map[string][]string{
		m + "/internal/domain/guard":   {m + "/internal/domain/account", m + "/internal/app/plan"},
		m + "/internal/domain/account": {m + "/internal/app/plan", m + "/internal/domain/words"},
		m + "/internal/app/view":       {m + "/internal/facts/index"},
		m + "/internal/app/loop":       {m + "/internal/domain/guard"},
		m + "/internal/app/plan":       {m + "/internal/domain/guard"},
	}
	domains := map[string]string{
		"internal/domain/guard": "HOST-7", "internal/domain/account": "HOST-5", "internal/app/plan": "ORCH-2",
		"internal/app/view": "HOST-12", "internal/facts/index": "ORCH-7", "internal/domain/words": "contract",
		"internal/app/loop": "ORCH-2",
	}
	rows := []dependency{
		{via: "direct", importer: "HOST-7", imported: "HOST-5"},
		{via: "contract", importer: "HOST-12", imported: "ORCH-7"},
	}
	got := pairImportFaults(rows, crossDomain(m, imports, nil, domains), map[string]string{
		"HOST-7 -> ORCH-2": " ", "HOST-7 -> HOST-5": "drawn", "ORCH-1 -> HOST-5": "gone",
		"ORCH-2 -> HOST-7": "app/plan imports domain/guard; app/plan imports domain/gone",
	})
	want := []string{
		"HOST-12 -> ORCH-7 is no direct import of testdata/pairs.tsv: internal/app/view imports internal/facts/index",
		"HOST-5 -> ORCH-2 is no direct import of testdata/pairs.tsv: internal/domain/account imports internal/app/plan",
		"importsOffTable HOST-7 -> ORCH-2 says nothing: write the imports that make it",
		"importsOffTable ORCH-2 -> HOST-7 does not list app/loop imports domain/guard: an import off the table is not added",
		"importsOffTable ORCH-2 -> HOST-7 lists app/plan imports domain/gone, which no import makes now: take it out, the list only shrinks",
		"importsOffTable holds HOST-7 -> HOST-5, which testdata/pairs.tsv has as a direct import: take it out",
		"importsOffTable holds ORCH-1 -> HOST-5, which no import makes now: take it out, the list only shrinks",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
