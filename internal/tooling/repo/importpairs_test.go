package repo

// An import is mechanism 1, and nothing
// else crosses a domain boundary as Go. Each import between two packages of
// the facts, domain and application layers is a pair of their domains
// (testdata/domain), and the pair must be a mechanism-1 row of
// testdata/importpairs.tsv. One way only, code within the table.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// importPairs are the cross-domain pairs that imports carry today and the
// table has no mechanism-1 row for: FAULT (#1436, 1 Nov), for
// the table or the code to answer. A ratchet in the layer baseline's style:
// an entry no import makes any more fails until it is taken out, and none
// is added, and each value says why the import stands, with no plan id
// (TestEveryUnpairedImportSaysWhy), with one exception (hub ruling, run log 4 Nov): a package that
// moves out of a legacy one keeps the pairs the legacy package already made,
// and a move adds no import. Such an entry's value begins "moved from
// <legacy package> (legacy) by <ticket>".
func importPairs() map[string]string {
	return map[string]string{
		"D15 -> D1":  "view/read imports app/observe, domain/state and plan",
		"D15 -> D10": "view/read imports facts/ledger, facts/spool and index; the table has it as mechanism 4",
		"D15 -> D2":  "view/read imports config, formation, phase and registry",
		"D15 -> D30": "view/read imports facts/runlog",
		"D15 -> D6":  "view/read imports domain/guard",
		"D27 -> D1":  "report reads states from observe.Gather",
		"D27 -> D10": "report, talk and watch import facts/spool",
		"D27 -> D2":  "report imports config",
		"D27 -> D24": "talk and watch import facts/inbox",
		"D28 -> D6":  "jobs imports domain/gate",
		"D2 -> D6":   "formation imports domain/gate",
		"D30 -> D2":  "facts/runlog imports formation",
		"D6 -> D1":   "moved from internal/hook (legacy) by #939; app/hooks imports domain/state and plan",
		"D6 -> D10":  "moved from internal/hook (legacy) by #939; app/hooks imports facts/spool",
		"D6 -> D24":  "moved from internal/hook (legacy) by #952; app/hooks imports facts/inbox",
		"D6 -> D25":  "moved from internal/hook (legacy) by #942; app/hooks.Brief renders through domain/brief",
		"D6 -> D27":  "moved from internal/hook (legacy) by #952; app/hooks imports talk",
	}
}

// crossDomain is each pair of domains, "D6 -> D15", that an import between
// two packages of L2 to L4 makes, with the imports that make it. A package
// in X, or with no domain, makes no pair: the domain test holds those.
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
			if from == into || !domainID.MatchString(from) || !domainID.MatchString(into) {
				continue
			}
			k := from + " -> " + into
			out[k] = append(out[k], fmt.Sprintf("%s (%s) imports %s (%s)", rel, from, to, into))
		}
	}
	for _, v := range out {
		slices.Sort(v)
	}
	return out
}

// pairImportFaults are the pairs in found that are no mechanism-1 row of
// rows and not in known, a pair the table holds by another mechanism only,
// and each entry of known no import makes.
func pairImportFaults(rows []pairRow, found map[string][]string, known map[string]string) []string {
	byPair := map[string][]int{}
	for _, r := range rows {
		byPair[r.caller+" -> "+r.callee] = r.mechanisms
	}
	var out []string
	for k, why := range found {
		ms, listed := byPair[k]
		_, kept := known[k]
		switch {
		case slices.Contains(ms, 1) && kept:
			out = append(out, fmt.Sprintf("importPairs holds %s, which testdata/importpairs.tsv has as a mechanism-1 row: take it out, the list only shrinks", k))
		case slices.Contains(ms, 1) || kept:
		case listed:
			out = append(out, fmt.Sprintf("%s: the table has %s by mechanism %v, never 1, so no import may cross it: %s", k, k, ms, strings.Join(why, "; ")))
		default:
			out = append(out, fmt.Sprintf("%s is no mechanism-1 row of testdata/importpairs.tsv: %s", k, strings.Join(why, "; ")))
		}
	}
	for k := range known {
		if _, ok := found[k]; !ok {
			out = append(out, fmt.Sprintf("importPairs holds %s, which no import makes now: take it out, the list only shrinks", k))
		}
	}
	slices.Sort(out)
	return out
}

// Every import between two domains is a mechanism-1 row of the pair table,
// or one of the pairs the FAULT lists.
//
// What it costs when this fails: a domain reaches into another by a Go
// import the table never drew, and the boundary the contracts hold is one
// the code has already crossed.
func TestImportsEqualThePairTable(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	domains, faults := readDomains(filepath.Join("testdata", "domain"))
	b, err := os.ReadFile(filepath.Join("testdata", "importpairs.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	rows, rowFaults := parsePairs(string(b))
	if f := slices.Concat(faults, rowFaults); len(f) > 0 {
		t.Fatalf("the domains or the pairs could not be read: %s", strings.Join(f, "; "))
	}
	found := crossDomain(module, imports, legacy, domains)
	if len(found) == 0 {
		t.Fatal("no import crosses a domain, so this checked nothing")
	}
	for _, f := range pairImportFaults(rows, found, importPairs()) {
		t.Error(f)
	}
}

// The check, against planted packages: D5 importing D1, which only D1's
// call the other way is; D15 importing D10, which the table has by
// mechanism 4; a pair the table has by mechanism 1; and a known pair no
// import makes.
func TestThePairTestFindsAnImportOffTheTable(t *testing.T) {
	t.Parallel()
	const m = "example.com/skein"
	imports := map[string][]string{
		m + "/internal/domain/guard":   {m + "/internal/domain/account", m + "/internal/app/plan"},
		m + "/internal/domain/account": {m + "/internal/app/plan", m + "/internal/kernel/spec"},
		m + "/internal/app/view":       {m + "/internal/facts/index"},
	}
	domains := map[string]string{
		"internal/domain/guard": "D6", "internal/domain/account": "D5", "internal/app/plan": "D1",
		"internal/app/view": "D15", "internal/facts/index": "D10",
	}
	rows := []pairRow{
		{caller: "D1", callee: "D5", mechanisms: []int{1}},
		{caller: "D15", callee: "D10", mechanisms: []int{4}},
		{caller: "D6", callee: "D5", mechanisms: []int{1}},
	}
	got := pairImportFaults(rows, crossDomain(m, imports, nil, domains), map[string]string{"D6 -> D1": "planted", "D27 -> D2": "gone"})
	want := []string{
		"D15 -> D10: the table has D15 -> D10 by mechanism [4], never 1, so no import may cross it: internal/app/view (D15) imports internal/facts/index (D10)",
		"D5 -> D1 is no mechanism-1 row of testdata/importpairs.tsv: internal/domain/account (D5) imports internal/app/plan (D1)",
		"importPairs holds D27 -> D2, which no import makes now: take it out, the list only shrinks",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// planID is a plan row id, v<version>-<domain>-<number>, anywhere in a value.
var planID = regexp.MustCompile(`\bv[0-9]+(\.[0-9]+)*(\.x)?-[A-Z0-9]+-[0-9]+\b`)

// saysWhy is each importPairs entry whose value gives no reason, or names a
// plan row id.
func saysWhy(known map[string]string) []string {
	var out []string
	for k, v := range known {
		if strings.TrimSpace(v) == "" || planID.MatchString(v) {
			out = append(out, fmt.Sprintf("importPairs %s = %q: write why the import stands, with no plan id", k, v))
		}
	}
	slices.Sort(out)
	return out
}

// Every importPairs value says why the import stands, and names no plan id.
//
// What it costs when this fails: an import off the table is accepted with no
// word of why, and the list that only shrinks never does.
func TestEveryUnpairedImportSaysWhy(t *testing.T) {
	t.Parallel()
	if len(importPairs()) == 0 {
		t.Fatal("importPairs is empty, so this checked nothing")
	}
	for _, f := range saysWhy(importPairs()) {
		t.Error(f)
	}
	got := saysWhy(map[string]string{"D6 -> D1": "planted", "D6 -> D2": "", "D6 -> D3": " ", "D6 -> D4": "a plan row : why", "D6 -> D5": "v9.9-AB-123 : why"})
	if len(got) != 3 {
		t.Errorf("planted values: %d faults, want the empty, the blank and the plan id:\n%s", len(got), strings.Join(got, "\n"))
	}
}
