package repo

// Hard rule 8 (7.7) in the databases: a fact, a row of a table the schema
// declares record.Fact, is written once and never changed. The statements
// that change or delete one today are rows of testdata/append-baseline.txt,
// each with its reason, and the list only shrinks. A claim's upsert is the
// one change the rule allows, and needs no row.

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/record"
)

// appendBaseline is the statements that change a fact today, one a line:
// the table, what it does to it, the package and the declaration that holds
// it, how many, and after them the reason.
const appendBaseline = "testdata/append-baseline.txt"

// anyTable stands for the table of a statement whose text has none, only a
// place one is put in: it may be a fact's, so it is held as one.
const anyTable = "*"

// sqlWrite finds each statement that writes a row, or the part of an insert
// that changes the one in its way. Its table is empty where the text ends
// before it, as where one is put in as it runs.
var sqlWrite = regexp.MustCompile(`(?i)\b(?:` +
	`(INSERT\s+OR\s+REPLACE\s+INTO|INSERT\s+INTO|DELETE\s+FROM|TRUNCATE\s+TABLE|MERGE\s+INTO)\s+([\w.%\[\]"]*)` +
	`|(UPDATE)\s+(?:([\w.%\[\]"]+)(?:\s+(?:AS\s+)?\w+)?\s+SET\b|$)` +
	`|(DO\s+UPDATE)\b)`)

// sqlWords are what a file with such a statement holds, so no other is parsed.
var sqlWords = regexp.MustCompile(`(?i)\b(?:UPDATE|INSERT|DELETE\s+FROM|TRUNCATE\s+TABLE|MERGE\s+INTO)\s`)

// sqlStatement is one writing statement: its table, what it does, the file,
// and the function, constant or variable that holds it, a value being one of
// the last two, which another file can run by its name.
type sqlStatement struct {
	table, verb, file, decl string
	value                   bool
}

// sqlStatements is every writing statement in the strings of files.
func sqlStatements(files map[string][]byte) ([]sqlStatement, error) {
	var out []sqlStatement
	fset := token.NewFileSet()
	for name, src := range files {
		if !sqlWords.Match(src) {
			continue
		}
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, d := range f.Decls {
			for decl, node := range declared(d) {
				for _, s := range statementsIn(node) {
					s.file, s.decl = name, decl
					_, s.value = node.(*ast.ValueSpec)
					out = append(out, s)
				}
			}
		}
	}
	return out, nil
}

// factChanges is each statement in files that changes or deletes a row of a
// table facts holds, or of one its text does not name, as "table verb
// package:declaration", with how many.
func factChanges(files map[string][]byte, facts map[string]bool) (map[string]int, error) {
	all, err := sqlStatements(files)
	out := map[string]int{}
	for _, s := range all {
		if s.verb == "INSERT_INTO" || s.table == "claims" && s.verb == "DO_UPDATE" || !facts[s.table] && s.table != anyTable {
			continue
		}
		out[s.table+" "+s.verb+" "+path.Dir(s.file)+":"+s.decl]++
	}
	return out, err
}

// declared are d's parts by name: a function, a method with its type, or
// each constant and variable of a block.
func declared(d ast.Decl) map[string]ast.Node {
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv != nil && len(d.Recv.List) == 1 {
			t := d.Recv.List[0].Type
			if p, ok := t.(*ast.StarExpr); ok {
				t = p.X
			}
			if id, ok := t.(*ast.Ident); ok {
				return map[string]ast.Node{id.Name + "." + d.Name.Name: d}
			}
		}
		return map[string]ast.Node{d.Name.Name: d}
	case *ast.GenDecl:
		out := map[string]ast.Node{}
		for _, s := range d.Specs {
			if v, ok := s.(*ast.ValueSpec); ok {
				out[v.Names[0].Name] = v
			}
		}
		return out
	}
	return nil
}

// statementsIn is each writing statement in the strings of n, in the order
// they stand. An insert's own DO UPDATE may be a string of its own after it,
// so its table is that of the last insert before it.
func statementsIn(n ast.Node) []sqlStatement {
	var out []sqlStatement
	inserted := anyTable
	ast.Inspect(n, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		text, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		for _, m := range sqlWrite.FindAllStringSubmatch(text, -1) {
			verb := strings.ToUpper(strings.Join(strings.Fields(m[1]+m[3]+m[5]), "_"))
			table := strings.ToLower(strings.Trim(m[2]+m[4], `"`))
			if table == "" || strings.Contains(table, "%") {
				table = anyTable
			}
			if strings.HasPrefix(verb, "INSERT") {
				inserted = table
			} else if verb == "DO_UPDATE" {
				table = inserted
			}
			out = append(out, sqlStatement{table: table, verb: verb})
		}
		return true
	})
	return out
}

// baselineOf is text's rows, the count by the statement's words, and each
// row that is not whole.
func baselineOf(text string) (rows map[string]int, faults []string) {
	rows = map[string]int{}
	for i, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		p := strings.SplitN(l, " ", 5)
		if len(p) < 5 || strings.TrimSpace(p[4]) == "" {
			faults = append(faults, fmt.Sprintf("line %d is not a table, a verb, a place, a count and a reason: %q", i+1, l))
			continue
		}
		key := strings.Join(p[:3], " ")
		n, err := strconv.Atoi(p[3])
		if _, twice := rows[key]; twice || err != nil || n < 1 {
			faults = append(faults, fmt.Sprintf("line %d has no count over 0, or is listed twice: %q", i+1, l))
			continue
		}
		rows[key] = n
	}
	return rows, faults
}

// againstBaseline is where the statements found and the rows held differ.
func againstBaseline(found, held map[string]int) []string {
	keys := maps.Clone(found)
	maps.Copy(keys, held)
	var out []string
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		switch n := cmp.Compare(found[k], held[k]); {
		case n > 0:
			out = append(out, fmt.Sprintf("%s: %d in the code, %d held: a fact is written once; write a new row and read the newest one", k, found[k], held[k]))
		case n < 0:
			out = append(out, fmt.Sprintf("%s: %d in the code, %d held: take the row down to what is left", k, found[k], held[k]))
		}
	}
	return out
}

// factTables are the tables whose rows are written once.
func factTables(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, tb := range record.Tables() {
		if tb.Kind == record.Fact {
			out[tb.Name] = true
		}
	}
	if !out["events"] || !out["ledger"] || out["bindings"] {
		t.Fatalf("the schema's facts read as %v", slices.Sorted(maps.Keys(out)))
	}
	return out
}

// No statement in the tree's code changes or deletes a fact beyond the
// baseline's rows, and no row outlives its statement. Planted ones are
// found: a new constant, an insert's DO UPDATE in the string after it, a
// delete whose table is put in as it runs, a newUpsert of a fact's table or
// of one its call does not spell out; a claim's upsert, a tombstone's insert,
// and a live row's update and newUpsert are not.
//
// What it costs when this fails: what an agent did is written over, and a
// report of last week reads what the last write left.
func TestRule08Statements(t *testing.T) {
	t.Parallel()
	facts := factTables(t)
	files := map[string][]byte{}
	var held []byte
	for f, file := range repoTree(t) {
		switch {
		case f == "internal/tooling/repo/"+appendBaseline:
			held = file.Data
		case strings.HasSuffix(f, ".go") && !strings.HasSuffix(f, "_test.go") && !strings.HasPrefix(f, "internal/tooling/"):
			files[f] = file.Data
		}
	}
	found, err := factChanges(files, facts)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("no statement was found, so this checked nothing")
	}
	rows, faults := baselineOf(string(held))
	if faults = append(faults, againstBaseline(found, rows)...); len(faults) != 0 {
		t.Errorf("%s:\n%s", appendBaseline, strings.Join(faults, "\n"))
	}

	planted, err := factChanges(map[string][]byte{"internal/database/store/new.go": []byte("package store\n" +
		"const stNew = `UPDATE api_calls SET ok = 0`\n" +
		"var stBatch = newBatch(`INSERT INTO steps (id) VALUES `, ` ON CONFLICT (id) DO UPDATE SET seq = excluded.seq`, 1)\n" +
		"func (w *Writer) drop(table string) string { return `delete from ` + table }\n" +
		"const stClaim = `INSERT INTO claims (value) VALUES (?) ON CONFLICT DO UPDATE SET value = excluded.value`\n" +
		"const stTomb = `INSERT INTO tombstones (id) VALUES (?)`\n" +
		"const stLive = `UPDATE bindings SET agent = ?`\n" +
		"var livePut = newUpsert(`UPDATE bindings SET`, `INSERT INTO bindings`, `agent`, `pid`)\n" +
		"var factPut = newUpsert(`UPDATE events SET`, `INSERT INTO events`, `id`, `at`)\n" +
		"var anyPut = newUpsert(`UPDATE `+table+` SET`, `INSERT INTO `+table, `id`, `at`)\n")}, facts)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		"api_calls UPDATE internal/database/store:stNew":    1,
		"steps DO_UPDATE internal/database/store:stBatch":   1,
		"* DELETE_FROM internal/database/store:Writer.drop": 1,
		"events UPDATE internal/database/store:factPut":     1,
		"* UPDATE internal/database/store:anyPut":           1,
	}
	if !maps.Equal(planted, want) {
		t.Errorf("the planted statements:\n got %v\nwant %v", planted, want)
	}
	stale := againstBaseline(map[string]int{}, map[string]int{"api_calls UPDATE internal/database/store:stGone": 1})
	if len(stale) != 1 || !strings.Contains(stale[0], "stGone: 0 in the code, 1 held") {
		t.Errorf("a row whose statement went reads %q", stale)
	}
	if _, faults := baselineOf("api_calls UPDATE internal/database/store:stNew 1\n"); len(faults) != 1 {
		t.Errorf("a row with no reason reads %q, want one fault", faults)
	}
}
