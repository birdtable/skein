package repo

// Hard rule 5 (7.7) in the databases: a table has one writer. Each table
// the schema or the store makes has its owner in testdata/table-owners.txt,
// the one file whose statements write it; a second file that writes one
// today is a row of its own there, with its reason, and those only go.

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/record"
)

// tableOwners is each table's owner, one a line: "table file", "table -
// reason" for one that no statement writes, and "table also file reason"
// for a second file that writes it.
const tableOwners = "testdata/table-owners.txt"

// tableWriters is which files write each table, each with the declaration
// that holds the statement: the file it stands in, and each other file that
// names the constant or variable that holds it.
func tableWriters(files map[string][]byte) (map[string]map[string]string, error) {
	all, err := sqlStatements(files)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	add := func(table, file, decl string) {
		if out[table] == nil {
			out[table] = map[string]string{}
		}
		out[table][file] = decl
	}
	held := map[string][]sqlStatement{}
	for _, s := range all {
		add(s.table, s.file, s.decl)
		if s.value {
			held[s.decl] = append(held[s.decl], s)
		}
	}
	for name, src := range files {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(held)), func(decl string) bool { return bytes.Contains(src, []byte(decl)) }) {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				for _, s := range held[id.Name] {
					if s.file != name && (path.Dir(s.file) == path.Dir(name) || id.IsExported()) {
						add(s.table, name, s.decl)
					}
				}
			}
			return true
		})
	}
	return out, nil
}

// ownersOf is text's rows: each table's owner, "-" where nothing writes it,
// and the other files that write it today; and each row that is not whole.
func ownersOf(text string) (owner map[string]string, also map[string][]string, faults []string) {
	owner, also = map[string]string{}, map[string][]string{}
	for i, l := range strings.Split(text, "\n") {
		p := strings.Fields(l)
		if len(p) == 0 || strings.HasPrefix(p[0], "#") {
			continue
		}
		switch {
		case len(p) > 3 && p[1] == "also" && !slices.Contains(also[p[0]], p[2]):
			also[p[0]] = append(also[p[0]], p[2])
		case owner[p[0]] == "" && (len(p) == 2 && p[1] != "-" || len(p) > 2 && p[1] == "-"):
			owner[p[0]] = p[1]
		default:
			faults = append(faults, fmt.Sprintf("line %d is no owner, no second writer with its reason, or is listed twice: %q", i+1, l))
		}
	}
	return owner, also, faults
}

// ownerFaults is where the tables, what writes them and the rows differ.
func ownerFaults(tables map[string]bool, writers map[string]map[string]string, owner map[string]string, also map[string][]string) []string {
	var out []string
	for _, t := range slices.Sorted(maps.Keys(tables)) {
		own := owner[t]
		switch {
		case own == "":
			out = append(out, t+" has no owner row")
			continue
		case own != "-" && writers[t][own] == "":
			out = append(out, fmt.Sprintf("%s is owned by %s, which holds no statement that writes it", t, own))
		}
		for _, f := range slices.Sorted(maps.Keys(writers[t])) {
			if f != own && !slices.Contains(also[t], f) {
				out = append(out, fmt.Sprintf("%s is written in %s (%s), and its owner is %s: write it there", t, f, writers[t][f], own))
			}
		}
		for _, f := range also[t] {
			if writers[t][f] == "" || f == own {
				out = append(out, fmt.Sprintf("%s has a row for %s, which is no second writer of it: take the row off", t, f))
			}
		}
	}
	for _, t := range slices.Sorted(maps.Keys(owner)) {
		if !tables[t] {
			out = append(out, t+" has an owner row and is no table")
		}
	}
	return out
}

// Every table has an owner row, and only the owner's file writes it, but
// for the second writers listed. A statement's constant named in another
// file is that file writing the table, and so is a statement of its own;
// a table with no row, and a row nothing answers to, are found as well.
//
// What it costs when this fails: two files write one table, each with its
// own idea of what a row holds, and the last one to run wins.
func TestRule05Tables(t *testing.T) {
	t.Parallel()
	tables := map[string]bool{anyTable: true}
	for _, tb := range record.Tables() {
		tables[tb.Name] = true
	}
	files := map[string][]byte{}
	var rows string
	for f, file := range repoTree(t) {
		switch {
		case f == "internal/tooling/repo/"+tableOwners:
			rows = string(file.Data)
		case strings.HasSuffix(f, ".go") && !strings.HasSuffix(f, "_test.go") && !strings.HasPrefix(f, "internal/tooling/"):
			files[f] = file.Data
		}
	}
	writers, err := tableWriters(files)
	if err != nil {
		t.Fatal(err)
	}
	for table, by := range writers {
		for f := range by {
			if strings.HasPrefix(f, "internal/database/") {
				tables[table] = true
			}
		}
	}
	owner, also, faults := ownersOf(rows)
	if faults = append(faults, ownerFaults(tables, writers, owner, also)...); len(faults) != 0 {
		t.Errorf("%s:\n%s", tableOwners, strings.Join(faults, "\n"))
	}

	planted, err := tableWriters(map[string][]byte{
		"internal/database/store/events.go": []byte("package store\nconst stEvent = `INSERT INTO events (id) VALUES (?)`\n"),
		"internal/database/store/upkeep.go": []byte("package store\nfunc (w *Writer) keep() { w.run(stEvent) }\nfunc (w *Writer) drop() { w.run(`DELETE FROM steps`) }\n"),
		"internal/surfaces/web/events.go":   []byte("package web\nvar stEvent = 1\nvar n = stEvent\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	owner, also, _ = ownersOf("events internal/database/store/events.go\nsteps internal/database/store/steps.go\nruns - nothing yet\nruns also internal/database/store/upkeep.go a reason\ngone - nothing yet\n")
	got := ownerFaults(map[string]bool{"events": true, "steps": true, "runs": true, "links": true}, planted, owner, also)
	want := []string{
		"events is written in internal/database/store/upkeep.go (stEvent), and its owner is internal/database/store/events.go: write it there",
		"links has no owner row",
		"runs has a row for internal/database/store/upkeep.go, which is no second writer of it: take the row off",
		"steps is owned by internal/database/store/steps.go, which holds no statement that writes it",
		"steps is written in internal/database/store/upkeep.go (Writer.drop), and its owner is internal/database/store/steps.go: write it there",
		"gone has an owner row and is no table",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the planted tables read:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if _, _, faults := ownersOf("events also internal/database/store/upkeep.go\nruns -\nsteps a.go\nsteps b.go\n"); len(faults) != 3 {
		t.Errorf("a second writer and an unwritten table with no reason, and a table listed twice, read %q", faults)
	}
}
