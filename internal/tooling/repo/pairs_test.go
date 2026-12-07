package repo

// testdata/pairs.tsv is which domain depends on which, by the ids of
// testdata/domains.tsv. This holds the file itself to be readable and to
// name only domains that are there; it does not yet hold the code to it.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type dependency struct {
	from, to, kind, transport, via string
	importer, imported             string
	message, ifAway, settled       string
	line                           int
}

// dependencyColumns is the header of testdata/pairs.tsv.
func dependencyColumns() []string {
	return []string{"from", "to", "kind", "transport", "via", "importer", "imported", "message", "if away", "settled"}
}

// dependencyKinds, dependencyTransports and dependencyVias are what each
// closed column may hold. A carrier or a way in that the tree does not have
// yet is added here by the change that adds it.
func dependencyKinds() []string { return []string{"asks", "reads", "sends to", "is told by", "starts"} }

func dependencyTransports() []string {
	return []string{"in process", "local socket", "loopback HTTP"}
}

func dependencyVias() []string {
	return []string{"direct", "contract", "event table agent_state", "event table runs", "none", "-"}
}

// domainIDs are the catalogue's domains that stand: one merged into another
// is not an end of a dependency.
func domainIDs(rows []catalogueRow) map[string]bool {
	ids := map[string]bool{}
	for _, r := range rows {
		if len(r.mergedInto) == 0 {
			ids[r.id] = true
		}
	}
	return ids
}

// parseDependency reads one row's cells and says what is wrong with them.
func parseDependency(n int, f []string, ids map[string]bool) (d dependency, faults []string) {
	d = dependency{from: f[0], to: f[1], kind: f[2], transport: f[3], via: f[4], importer: f[5], imported: f[6], message: f[7], ifAway: f[8], settled: f[9], line: n}
	fault := func(format string, a ...any) {
		faults = append(faults, fmt.Sprintf("pairs.tsv:%d: ", n)+fmt.Sprintf(format, a...))
	}
	for _, id := range []string{d.from, d.to} {
		if !ids[id] {
			fault("%q is no domain of testdata/domains.tsv", id)
		}
	}
	for _, id := range []string{d.importer, d.imported} {
		if id != "-" && id != "contract" && !ids[id] {
			fault("%q imports or is imported and is no domain, contract or -", id)
		}
	}
	for _, c := range []struct {
		column, value string
		may           []string
	}{
		{"kind", d.kind, dependencyKinds()},
		{"transport", d.transport, dependencyTransports()},
		{"via", d.via, dependencyVias()},
		{"settled", d.settled, []string{"yes", "no"}},
	} {
		if !slices.Contains(c.may, c.value) {
			fault("%s %q is not one of %s", c.column, c.value, strings.Join(c.may, ", "))
		}
	}
	if d.message == "" || d.ifAway == "" {
		fault("an empty cell is written -")
	}
	return d, faults
}

// parseDependencies reads the table: a header, then ten tab-separated cells a
// line; blank and # lines are skipped. A dependency is one from, kind, to and
// via, and is there once.
func parseDependencies(text string, ids map[string]bool) (rows []dependency, faults []string) {
	// the words the table does not hold: parties of the old table that are no domain
	notYet := regexp.MustCompile(`(?i)\b(runner|server|form|machine)s?\b`)
	columns := dependencyColumns()
	seen := map[string]int{}
	header := false
	for n, line := range strings.Split(text, "\n") {
		n++
		if w := notYet.FindString(line); w != "" {
			faults = append(faults, fmt.Sprintf("pairs.tsv:%d: the word %q is not for this table", n, w))
		}
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != len(columns) {
			faults = append(faults, fmt.Sprintf("pairs.tsv:%d wants %d tab-separated cells, got %d", n, len(columns), len(f)))
			continue
		}
		if !header {
			header = true
			if !slices.Equal(f, columns) {
				faults = append(faults, fmt.Sprintf("pairs.tsv:%d is not the header %s", n, strings.Join(columns, ", ")))
			}
			continue
		}
		d, rf := parseDependency(n, f, ids)
		faults = append(faults, rf...)
		key := strings.Join([]string{d.from, d.kind, d.to, d.via}, " ")
		if first, dup := seen[key]; dup {
			faults = append(faults, fmt.Sprintf("pairs.tsv:%d: %s is also on line %d", n, key, first))
		}
		seen[key] = n
		rows = append(rows, d)
	}
	if !header {
		faults = append(faults, "pairs.tsv has no header")
	}
	return rows, faults
}

// importCycles are the cycles among the direct imports the table draws.
func importCycles(rows []dependency) []string {
	edges := map[string][]string{}
	for _, d := range rows {
		if d.via == "direct" && d.importer != "-" && d.imported != "-" && d.importer != d.imported {
			edges[d.importer] = append(edges[d.importer], d.imported)
		}
	}
	var out []string
	state := map[string]int{} // 1 on the path, 2 done
	var walk func(n string, path []string)
	walk = func(n string, path []string) {
		state[n] = 1
		for _, m := range edges[n] {
			switch state[m] {
			case 0:
				walk(m, append(path, m))
			case 1:
				out = append(out, "a cycle of direct imports: "+strings.Join(append(path, m), " -> "))
			}
		}
		state[n] = 2
	}
	nodes := make([]string, 0, len(edges))
	for n := range edges {
		nodes = append(nodes, n)
	}
	slices.Sort(nodes)
	for _, n := range nodes {
		if state[n] == 0 {
			walk(n, []string{n})
		}
	}
	return out
}

// pairs.tsv parses, names only domains of the catalogue, holds each
// dependency once and draws no cycle of direct imports; the check reds each
// of those written wrong.
//
// What it costs when this fails: the table the code is to be held to names a
// domain that is not there or draws a cycle, so no test could hold the code
// to it.
func TestPairTableParses(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("testdata", "pairs.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	rows, faults := parseDependencies(string(b), domainIDs(readCatalogue(t)))
	for _, f := range slices.Concat(faults, importCycles(rows)) {
		t.Error(f)
	}
	if len(rows) < 100 {
		t.Errorf("pairs.tsv holds %d dependencies, want over 100: it was read short", len(rows))
	}
	t.Logf("pairs.tsv: %d dependencies, none of them yet held against the code's imports", len(rows))

	ids := domainIDs([]catalogueRow{{id: "A-1"}, {id: "A-2"}, {id: "A-3"}, {id: "A-4", mergedInto: []string{"A-1"}}})
	head := strings.Join(dependencyColumns(), "\t") + "\n"
	row := func(from, to, kind, transport, via, importer, imported string) string {
		return strings.Join([]string{from, to, kind, transport, via, importer, imported, "-", "-", "yes"}, "\t") + "\n"
	}
	good := row("A-1", "A-2", "asks", "in process", "direct", "A-1", "A-2")
	for _, c := range []struct{ name, text, want string }{
		{"the good table", head + good, ""},
		{"a domain not in the catalogue", head + row("A-1", "A-9", "asks", "in process", "none", "-", "-"), `"A-9" is no domain`},
		{"a merged domain", head + row("A-4", "A-2", "asks", "in process", "none", "-", "-"), `"A-4" is no domain`},
		{"an importer that is no domain", head + row("A-1", "A-2", "asks", "in process", "direct", "A-9", "A-2"), `"A-9" imports`},
		{"a carrier the tree has not", head + row("A-1", "A-2", "asks", "pigeon", "none", "-", "-"), `transport "pigeon"`},
		{"a port the tree has not", head + row("A-1", "A-2", "asks", "in process", "port in A-1", "-", "-"), `via "port in A-1"`},
		{"an unknown kind", head + row("A-1", "A-2", "pokes", "in process", "none", "-", "-"), `kind "pokes"`},
		{"one of the four words", head + "# the machine\n" + good, `the word "machine"`},
		{"a dependency twice", head + good + good, "is also on line"},
		{"a cycle", head + good + row("A-2", "A-3", "asks", "in process", "direct", "A-2", "A-3") + row("A-3", "A-1", "asks", "in process", "direct", "A-3", "A-1"), "a cycle of direct imports"},
		{"a short row", head + "A-1\tA-2\n", "wants 10 tab-separated cells"},
		{"no header", good, "is not the header"},
	} {
		rows, faults := parseDependencies(c.text, ids)
		got := strings.Join(slices.Concat(faults, importCycles(rows)), "\n")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: found %q, want %q", c.name, got, c.want)
		}
	}
}
