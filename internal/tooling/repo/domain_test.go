package repo

// Every package has one domain: testdata/packages.tsv, a row per package with its folder below the
// module and the id of its domain. The ids are the domain catalogue's (testdata/domains.tsv), and
// three for what is no domain's: the shared contract, the test tooling and a program's wiring. A
// package that spans domains has the one that owns most of its code. The rows are sorted by folder,
// so two changes that add packages apart add lines apart.

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// packagesFile is the package table.
const packagesFile = "internal/tooling/repo/testdata/packages.tsv"

// packagesHeader is the table's first line.
const packagesHeader = "folder\tdomain"

// noDomain is the ids of a package that is no domain's.
func noDomain() []string { return []string{"contract", "tooling", "wiring"} }

// parsePackages reads the table's text against the catalogue: folder to id, and each fault of its
// shape. A row is whole only when it has the two columns, its folder is new and sorts after the one
// above it, and its id is a catalogue row that stands or one of noDomain.
func parsePackages(text string, catalogue []catalogueRow) (map[string]string, []string) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if lines[0] != packagesHeader {
		return nil, []string{fmt.Sprintf("the first line is %q, want %q", lines[0], packagesHeader)}
	}
	ids := noDomain()
	for _, d := range catalogue {
		if len(d.mergedInto) == 0 {
			ids = append(ids, d.id)
		}
	}
	out := map[string]string{}
	var faults []string
	last := ""
	for n, l := range lines[1:] {
		at := fmt.Sprintf("line %d", n+2)
		f := strings.Split(l, "\t")
		if len(f) != 2 {
			faults = append(faults, fmt.Sprintf("%s has %d columns, want 2, a package has one domain: %q", at, len(f), l))
			continue
		}
		folder, id := f[0], f[1]
		switch {
		case folder == last:
			faults = append(faults, fmt.Sprintf("%s: %s has a row already", at, folder))
		case folder < last:
			faults = append(faults, fmt.Sprintf("%s: %s is out of order, after %s: the rows are sorted by folder", at, folder, last))
		}
		last = folder
		if !slices.Contains(ids, id) {
			faults = append(faults, fmt.Sprintf("%s: %s names %q, which is no domain of %s and none of %s", at, folder, id, catalogueFile, strings.Join(noDomain(), ", ")))
		}
		out[folder] = id
	}
	return out, faults
}

// readPackages is the table, the test failed at once if its shape is not whole.
func readPackages(t *testing.T) map[string]string {
	t.Helper()
	domains, faults := parsePackages(readRepoFile(t, packagesFile), readCatalogue(t))
	if len(faults) > 0 {
		t.Fatalf("%s:\n%s", packagesFile, strings.Join(faults, "\n"))
	}
	return domains
}

// domainFaults holds the table against the module's packages: a package with no row, and a row
// with no package.
func domainFaults(module string, pkgs map[string][]string, domains map[string]string) []string {
	var faults []string
	have := map[string]bool{}
	for pkg := range pkgs {
		rel := strings.TrimPrefix(pkg, module+"/")
		have[rel] = true
		if _, ok := domains[rel]; !ok {
			faults = append(faults, fmt.Sprintf("%s has no domain: add its row to %s, where its folder sorts", rel, packagesFile))
		}
	}
	for rel := range domains {
		if !have[rel] {
			faults = append(faults, fmt.Sprintf("%s names %s, which is no package of the module: delete the row", packagesFile, rel))
		}
	}
	slices.Sort(faults)
	return faults
}

// What it costs when this fails: a package no domain owns, so no test can hold its imports to the
// map.
func TestEveryPackageHasOneDomain(t *testing.T) {
	t.Parallel()
	module, pkgs := goImports(t)
	for _, f := range domainFaults(module, pkgs, readPackages(t)) {
		t.Error(f)
	}
}

// The checks themselves, over a table made up here, so each refusal is seen to fire.
func TestDomainMapRefuses(t *testing.T) {
	t.Parallel()
	catalogue := []catalogueRow{{id: "CLI-1"}, {id: "HOST-9"}, {id: "WEB-4", mergedInto: []string{"CLI-1"}}}
	head := packagesHeader + "\n"
	for _, plant := range []struct{ name, text, want string }{
		{"two domains", head + "a\tCLI-1\tHOST-9\n", "has 3 columns"},
		{"no domain", head + "a\n", "has 1 columns"},
		{"an id of no domain", head + "a\tCLI-2\n", `names "CLI-2"`},
		{"a merged domain", head + "a\tWEB-4\n", `names "WEB-4"`},
		{"another word", head + "a\tshared\n", `names "shared"`},
		{"a repeated row", head + "a\tCLI-1\na\tCLI-1\n", "has a row already"},
		{"out of order", head + "b\tCLI-1\na\tCLI-1\n", "is out of order"},
		{"another header", "folder\tid\n", "the first line is"},
	} {
		if _, got := parsePackages(plant.text, catalogue); !strings.Contains(strings.Join(got, "\n"), plant.want) {
			t.Errorf("the plant %s passed: %q, want a fault naming %q", plant.name, got, plant.want)
		}
	}
	whole, faults := parsePackages(head+"a\tCLI-1\nb\twiring\nc\ttooling\nd\tcontract\n", catalogue)
	if len(faults) > 0 {
		t.Errorf("a whole table got %q", faults)
	}
	got := strings.Join(domainFaults("m", map[string][]string{"m/a": nil, "m/b": nil, "m/c": nil, "m/e": nil}, whole), "\n")
	for _, want := range []string{"e has no domain", "names d, which is no package"} {
		if !strings.Contains(got, want) {
			t.Errorf("no fault says %q; the faults:\n%s", want, got)
		}
	}
	if strings.Contains(got, "a has no domain") {
		t.Errorf("a is mapped and still faulted:\n%s", got)
	}
}
