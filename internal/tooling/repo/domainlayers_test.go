package repo

// testdata/layers.tsv gives each domain of the catalogue its layer, lowest first. A domain may
// import only domains in a lower layer of its own app, and the contract. In Skein Engine the Host
// and the Orchestrator are ordered each within itself, layer 0 (the adapters) lies under both, and
// no order is given between the two. The program's wiring lies above every domain. This reports
// the imports that do not go down; it does not yet fail the build on them.

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// layersFile is the layer table.
const layersFile = "internal/tooling/repo/testdata/layers.tsv"

// layersHeader is the table's first line.
const layersHeader = "id\tlayer"

// solvedPairs are the pairs of domains that needed each other, each as the one way it is solved:
// the first may import the second, and never the other way.
func solvedPairs() [][2]string {
	return [][2]string{
		{"HOST-2", "HOST-4"}, {"HOST-2", "HOST-8"}, {"HOST-8", "HOST-6"}, {"ORCH-12", "ORCH-8"},
	}
}

// parseLayers reads the table against the catalogue: id to layer, and each fault of its shape. The
// table is whole when every domain that stands has one layer, nothing else has any, and each of
// solvedPairs has its importer above what it imports.
func parseLayers(text string, catalogue []catalogueRow, pairs [][2]string) (map[string]int, []string) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if lines[0] != layersHeader {
		return nil, []string{fmt.Sprintf("the first line is %q, want %q", lines[0], layersHeader)}
	}
	ids := domainIDs(catalogue)
	out := map[string]int{}
	var faults []string
	for n, l := range lines[1:] {
		id, text, _ := strings.Cut(l, "\t")
		layer, err := strconv.Atoi(text)
		_, again := out[id]
		switch {
		case err != nil || layer < 0:
			faults = append(faults, fmt.Sprintf("line %d: %q wants an id and a layer, 0 or more", n+2, l))
		case !ids[id]:
			faults = append(faults, fmt.Sprintf("line %d: %q is no domain of %s", n+2, id, catalogueFile))
		case again:
			faults = append(faults, fmt.Sprintf("line %d: %s has a layer already", n+2, id))
		default:
			out[id] = layer
		}
	}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		if _, ok := out[id]; !ok {
			faults = append(faults, id+" has no layer: add its row")
		}
	}
	for _, p := range pairs {
		if out[p[0]] <= out[p[1]] {
			faults = append(faults, fmt.Sprintf("%s imports %s, so its layer is the higher one: %d is not above %d", p[0], p[1], out[p[0]], out[p[1]]))
		}
	}
	return out, faults
}

// The kinds of import that do not go down, in the order they are reported.
const (
	againstAPair   = "against a solved pair"
	notDown        = "not to a lower layer"
	anotherApp     = "into another app"
	intoWiring     = "of the wiring"
	fromContract   = "from the contract into a domain"
	betweenTheTwo  = "between the Host and the Orchestrator, which no order covers"
	adapterUpwards = "from the adapters up"
)

// wallKind is what is wrong with an import of domain b by domain a, "" for one that goes down.
func wallKind(a, b string, apps map[string]string, layers map[string]int) string {
	part := func(id string) string { p, _, _ := strings.Cut(id, "-"); return p }
	switch {
	case a == b || a == "tooling" || a == "wiring" || b == "contract":
		return ""
	case b == "wiring" || b == "tooling":
		return intoWiring
	case a == "contract":
		return fromContract
	case slices.Contains(solvedPairs(), [2]string{b, a}):
		return againstAPair
	case apps[a] != apps[b]:
		return anotherApp
	case layers[b] == 0 && layers[a] > 0:
		return ""
	case layers[a] == 0:
		return adapterUpwards
	case part(a) != part(b) && apps[a] == "Skein Engine":
		return betweenTheTwo
	case layers[b] >= layers[a]:
		return notDown
	}
	return ""
}

// wallImports is every import that does not go down, by kind: "a (A) imports b (B)".
func wallImports(module string, imports map[string][]string, domains map[string]string, catalogue []catalogueRow, layers map[string]int) map[string][]string {
	apps := map[string]string{}
	for _, r := range catalogue {
		apps[r.id] = r.app
	}
	out := map[string][]string{}
	for pkg, deps := range imports {
		rel := strings.TrimPrefix(pkg, module+"/")
		for _, d := range deps {
			to, ok := strings.CutPrefix(d, module+"/")
			a, b := domains[rel], domains[to]
			if !ok || a == "" || b == "" {
				continue
			}
			if k := wallKind(a, b, apps, layers); k != "" {
				out[k] = append(out[k], fmt.Sprintf("%s (%s) imports %s (%s)", rel, a, to, b))
			}
		}
	}
	for _, v := range out {
		slices.Sort(v)
	}
	return out
}

// What it costs when this fails: the layer table no longer covers the catalogue, so an import
// cannot be said to go up or down.
func TestImportsGoDownTheLayers(t *testing.T) {
	t.Parallel()
	catalogue := readCatalogue(t)
	layers, faults := parseLayers(readRepoFile(t, layersFile), catalogue, solvedPairs())
	if len(faults) > 0 {
		t.Fatalf("%s:\n%s", layersFile, strings.Join(faults, "\n"))
	}
	module, imports := goImports(t)
	found := wallImports(module, imports, readPackages(t), catalogue, layers)
	for _, k := range []string{againstAPair, notDown, adapterUpwards, anotherApp, betweenTheTwo, fromContract, intoWiring} {
		t.Logf("%d imports %s", len(found[k]), k)
		for _, f := range found[k] {
			t.Log("  " + f)
		}
	}
}

// The checks themselves, over tables and a module made up here, so each refusal and each kind of
// import is seen.
func TestTheLayerCheckFindsEachKind(t *testing.T) {
	t.Parallel()
	engine := func(id string) catalogueRow { return catalogueRow{id: id, app: "Skein Engine"} }
	catalogue := []catalogueRow{
		engine("HOST-2"), engine("HOST-4"), engine("HOST-11"), engine("ORCH-1"), {id: "CLI-1", app: "Skein CLI"},
	}
	pairs := [][2]string{{"HOST-2", "HOST-4"}}
	head := layersHeader + "\n"
	whole := head + "CLI-1\t1\nHOST-2\t2\nHOST-4\t1\nHOST-11\t0\nORCH-1\t1\n"
	layers, faults := parseLayers(whole, catalogue, pairs)
	if len(faults) > 0 {
		t.Fatalf("a whole table got %q", faults)
	}
	for _, plant := range []struct{ name, text, want string }{
		{"a domain with no layer", strings.Replace(whole, "ORCH-1\t1\n", "", 1), "ORCH-1 has no layer"},
		{"an id of no domain", whole + "HOST-3\t1\n", `"HOST-3" is no domain`},
		{"a second layer", whole + "CLI-1\t2\n", "has a layer already"},
		{"no number", whole + "CLI-1\tlow\n", "wants an id and a layer"},
		{"a pair upside down", strings.Replace(whole, "HOST-2\t2", "HOST-2\t1", 1), "1 is not above 1"},
		{"another header", "id\tlevel\n", "the first line is"},
	} {
		if _, got := parseLayers(plant.text, catalogue, pairs); !strings.Contains(strings.Join(got, "\n"), plant.want) {
			t.Errorf("the plant %s passed: %q, want a fault naming %q", plant.name, got, plant.want)
		}
	}
	domains := map[string]string{
		"h2": "HOST-2", "h4": "HOST-4", "h11": "HOST-11", "o": "ORCH-1", "c": "CLI-1", "w": "wiring", "k": "contract",
	}
	imports := map[string][]string{
		"m/h2":  {"m/h4", "m/h11", "m/k", "fmt"},
		"m/h4":  {"m/h2", "m/w"},
		"m/h11": {"m/h4"},
		"m/o":   {"m/h2"},
		"m/c":   {"m/h2"},
		"m/k":   {"m/c"},
		"m/w":   {"m/h2", "m/c"},
	}
	got := wallImports("m", imports, domains, catalogue, layers)
	want := map[string][]string{
		againstAPair:   {"h4 (HOST-4) imports h2 (HOST-2)"},
		intoWiring:     {"h4 (HOST-4) imports w (wiring)"},
		adapterUpwards: {"h11 (HOST-11) imports h4 (HOST-4)"},
		betweenTheTwo:  {"o (ORCH-1) imports h2 (HOST-2)"},
		anotherApp:     {"c (CLI-1) imports h2 (HOST-2)"},
		fromContract:   {"k (contract) imports c (CLI-1)"},
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("found %q, want %q", got, want)
	}
	if k := wallKind("HOST-4", "HOST-7", map[string]string{}, map[string]int{"HOST-4": 1, "HOST-7": 1}); k != notDown {
		t.Errorf("an import within one layer is %q, want %q", k, notDown)
	}
}
