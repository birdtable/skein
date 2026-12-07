package repo

// The check of testdata/tables.tsv against the tree: every table the tree
// defines, in the record's schema or as the store's own, has a row, every
// row names a table the tree defines, and each table has one role that
// writes it.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/record"
)

// tablesFile is the map of the tables and their writers.
const tablesFile = "testdata/tables.tsv"

// tableWriters are the roles that write a table: a fleet's Orchestrator,
// the Host of a machine, and what reads the sources.
func tableWriters() []string { return []string{"Orchestrator", "Host", "Ingest"} }

// storeTable is a CREATE TABLE in the store's own code: its tables beside
// the record's, which it renders from schema/record and names no table of.
var storeTable = regexp.MustCompile(`CREATE TABLE IF NOT EXISTS ([a-z_][a-z_0-9]*) \(`)

// The packages that define a table, as tables.tsv names them.
const (
	recordPackage = "schema/record"
	storePackage  = "internal/engine/store"
)

// parseTables reads tables.tsv into each table's writer, keyed "package
// table", and returns every fault the file holds on its own: a row that is
// not three cells, a writer that is not one of tableWriters, and a table
// with a second row, which would be a second writer.
func parseTables(text string) (map[string]string, []string) {
	writers := map[string]string{}
	var bad []string
	header := false
	for i, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cells := strings.Split(line, "\t")
		if !header {
			header = true
			if want := []string{"package", "table", "writer"}; !slices.Equal(cells, want) {
				bad = append(bad, fmt.Sprintf("line %d: the header is %q, want %q", i+1, cells, want))
			}
			continue
		}
		if len(cells) != 3 {
			bad = append(bad, fmt.Sprintf("line %d: %d cells, want package, table and writer", i+1, len(cells)))
			continue
		}
		key, w := cells[0]+" "+cells[1], cells[2]
		if !slices.Contains(tableWriters(), w) {
			bad = append(bad, fmt.Sprintf("line %d: %s's writer %q is not one role of %q", i+1, key, w, tableWriters()))
		}
		if was, dup := writers[key]; dup {
			bad = append(bad, fmt.Sprintf("line %d: %s has a second row, so two writers: %s and %s", i+1, key, was, w))
			continue
		}
		writers[key] = w
	}
	if !header {
		bad = append(bad, "no header row")
	}
	return writers, bad
}

// tableTreeFaults holds the map to the tables the tree defines, each keyed
// "package table": one the map leaves out, and a row that names none.
func tableTreeFaults(writers map[string]string, tree []string) []string {
	var bad []string
	for _, k := range tree {
		if _, ok := writers[k]; !ok {
			bad = append(bad, fmt.Sprintf("%s is defined in the tree and has no row in %s, so no writer", k, tablesFile))
		}
	}
	for k := range writers {
		if !slices.Contains(tree, k) {
			bad = append(bad, fmt.Sprintf("%s has a row in %s and is no table the tree defines", k, tablesFile))
		}
	}
	sort.Strings(bad)
	return bad
}

// treeTables are the tables the tree defines, keyed "package table": the
// record's, as its registry holds them, and the store's own, as its code
// creates them.
func treeTables(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, tb := range record.Tables() {
		out = append(out, recordPackage+" "+tb.Name)
	}
	files, err := filepath.Glob(filepath.Join(root(t), filepath.FromSlash(storePackage), "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("the store's files: %v, %d found", err, len(files))
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range storeTable.FindAllStringSubmatch(string(b), -1) {
			out = append(out, storePackage+" "+m[1])
		}
	}
	return out
}

// Every table the tree defines has one row in tables.tsv, naming the one
// role that writes it, and every row names a table the tree defines.
//
// What it costs when this fails: a table is written by a role nobody
// named, or by two, and nothing says which writer is wrong.
func TestEveryTableHasOneWriter(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(tablesFile)
	if err != nil {
		t.Fatal(err)
	}
	writers, bad := parseTables(string(b))
	bad = append(bad, tableTreeFaults(writers, treeTables(t))...)
	for _, f := range bad {
		t.Error(f)
	}
}

// The check reports each fault it exists for: a table with no row, a row of
// no table, a table with two writers, in two rows or in one cell, and a
// writer that is not a role.
//
// What it costs when this fails: tables.tsv drifts from the tree while its
// test stays green.
func TestTheTablesCheckReportsEachFault(t *testing.T) {
	t.Parallel()
	head := "package\ttable\twriter\n"
	tree := []string{"schema/record queue", "schema/record agent_state"}
	for name, tc := range map[string]struct {
		file string
		says string
	}{
		"a table with no row":       {head + "schema/record\tqueue\tOrchestrator\n", "schema/record agent_state is defined in the tree and has no row"},
		"a row of no table":         {head + "schema/record\tqueue\tOrchestrator\nschema/record\tagent_state\tHost\nschema/record\tgone\tHost\n", "schema/record gone has a row"},
		"two rows, two writers":     {head + "schema/record\tqueue\tOrchestrator\nschema/record\tagent_state\tHost\nschema/record\tqueue\tHost\n", "schema/record queue has a second row, so two writers"},
		"two writers in one cell":   {head + "schema/record\tqueue\tOrchestrator,Host\nschema/record\tagent_state\tHost\n", `writer "Orchestrator,Host" is not one role`},
		"a writer that is no role":  {head + "schema/record\tqueue\tthe Engine\nschema/record\tagent_state\tHost\n", `writer "the Engine" is not one role`},
		"a row short of its writer": {head + "schema/record\tqueue\nschema/record\tagent_state\tHost\n", "2 cells"},
	} {
		writers, bad := parseTables(tc.file)
		bad = append(bad, tableTreeFaults(writers, tree)...)
		if !slices.ContainsFunc(bad, func(f string) bool { return strings.Contains(f, tc.says) }) {
			t.Errorf("%s: the faults are %q, want one saying %q", name, bad, tc.says)
		}
	}
	whole := head + "schema/record\tqueue\tOrchestrator\nschema/record\tagent_state\tHost\n"
	if writers, bad := parseTables(whole); len(bad)+len(tableTreeFaults(writers, tree)) != 0 {
		t.Errorf("a whole map reports %q and %q", bad, tableTreeFaults(writers, tree))
	}
}
