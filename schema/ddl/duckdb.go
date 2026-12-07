package ddl

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/birdtable/skein/schema/record"
)

// DuckDB is the third dialect of the same data, in DuckDB's own types: a
// time is TIMESTAMPTZ, a length of time INTERVAL, a bool BOOLEAN, an amount DECIMAL(18, 9), a list of
// ids VARCHAR[], a blob BLOB and a free-form field JSON, which refuses
// text that does not parse. Every primary key is enforced. A table's single
// integer key named id is a surrogate, drawn from a sequence of its own made
// just before the table. A column whose name DuckDB reserves, or keeps for a
// type or function (at, end, offset), is quoted, in its CHECK too.
//
// A CHECK is the record's, read in DuckDB's types: where it holds a number,
// a time in it is its Unix milliseconds (epoch_ms), so the bound that says
// a time is milliseconds and a minute's start still hold; a CHECK that
// compares two times is as written; a blob's length is its octet_length.
//
// DuckDB writes no foreign key. It checks a key at each statement and
// cannot defer one to commit, as SQLite and PostgreSQL do here, nor add one
// to a table it has made; a feeder writes a child before its parent inside
// one transaction. Each relation is instead a query that counts its orphan
// rows (References), which a store's test runs.
//
//nolint:gochecknoglobals // a dialect is a value, as SQLite and Postgres are
var DuckDB Dialect = duckdb{}

// duckdb writes DuckDB's statements.
type duckdb struct{}

// duckTypes are the record's types as DuckDB names them.
//
//nolint:gochecknoglobals // the dialect's data, read only
var duckTypes = map[record.Type]string{
	record.Text:     "VARCHAR",
	record.Integer:  sqlBigint,
	record.Real:     "DOUBLE",
	record.Blob:     "BLOB",
	record.JSON:     "JSON",
	record.Time:     "TIMESTAMPTZ",
	record.Duration: "INTERVAL",
	record.Bool:     "BOOLEAN",
	record.Decimal:  "DECIMAL(18, 9)",
	record.TextList: "VARCHAR[]",
}

// duckBools are a bool's defaults, as the record writes them, in DuckDB.
//
//nolint:gochecknoglobals // the dialect's data, read only
var duckBools = map[string]string{"0": "false", "1": "true"}

// Table is t's CREATE TABLE: each column with its type, a sequence's next
// value for the surrogate key, NOT NULL unless it may be unread, its
// DEFAULT and its CHECK, then the key. It writes none of fks (DuckDB).
func (duckdb) Table(t record.Table, _ []ForeignKey) (string, error) {
	var lines []string
	sequence := ""
	for _, c := range t.Columns {
		ty, ok := duckTypes[c.Type]
		if !ok {
			return "", fmt.Errorf("table %s: column %s has type %q, which DuckDB is not given", t.Name, c.Name, c.Type)
		}
		line := "  " + duckName(c.Name) + " " + ty
		def, err := duckDefault(t, c)
		if err != nil {
			return "", err
		}
		if surrogate(t, c) {
			if c.Default != nil {
				return "", fmt.Errorf("table %s: the surrogate key %s has a DEFAULT, which its sequence gives", t.Name, c.Name)
			}
			name := t.Name + "_" + c.Name + "_seq"
			sequence = "CREATE SEQUENCE " + name + ";\n"
			def = "nextval('" + name + "')"
		}
		if def != "" {
			line += " DEFAULT " + def
		}
		if !c.Nullable {
			line += notNull
		}
		if c.Check != "" {
			line += " CHECK (" + duckCheck(t, c.Check) + ")"
		}
		lines = append(lines, line)
	}
	if len(t.PrimaryKey) > 0 {
		lines = append(lines, "  PRIMARY KEY ("+duckNames(t.PrimaryKey)+")")
	}
	return sequence + "CREATE TABLE " + t.Name + " (\n" + strings.Join(lines, ",\n") + "\n);", nil
}

// Index is ix's CREATE INDEX on t, UNIQUE where it is.
func (duckdb) Index(t record.Table, ix record.Index) string {
	return createIndex(t, ix, duckNames)
}

// Keys are none: DuckDB holds no relation as a key (DuckDB, References).
func (duckdb) Keys([]ForeignKey) []string { return nil }

// duckDefault is c's DEFAULT in DuckDB: a bool's 0 or 1 as false or true,
// any other as written, "" for none. A time, a length of time, a list or an
// amount with a
// default is refused, since none is read the same in DuckDB as elsewhere.
func duckDefault(t record.Table, c record.Column) (string, error) {
	if c.Default == nil {
		return "", nil
	}
	switch c.Type {
	case record.Bool:
		if b, ok := duckBools[*c.Default]; ok {
			return b, nil
		}
		return "", fmt.Errorf("table %s: bool %s defaults to %s, not 0 or 1", t.Name, c.Name, *c.Default)
	case record.Time, record.Duration, record.TextList, record.Decimal:
		return "", fmt.Errorf("table %s: column %s, a %s, has a DEFAULT, which DuckDB is not given", t.Name, c.Name, c.Type)
	default:
		return *c.Default, nil
	}
}

// duckReserved are the words DuckDB reserves or keeps for a type or a
// function, which a column may be named only quoted (duckdb_keywords(),
// the categories reserved and type_function, DuckDB 2.0).
//
//nolint:gochecknoglobals // the dialect's data, read only
var duckReserved = func() map[string]bool {
	m := map[string]bool{}
	for w := range strings.FieldsSeq(`all analyse analyze and any array as asc asymmetric both case cast check
		collate column constraint create default deferrable desc describe distinct do else end except false
		fetch for foreign from group having in initially intersect into lambda lateral leading limit not null
		offset on only or order pivot pivot_longer pivot_wider placing primary qualify references returning
		select show some summarize symmetric table then to trailing true union unique unpivot using variadic
		when where window with
		anti asof at authorization binary by collation columns concurrently cross freeze full generated glob
		ilike inner is isnull join left like map natural notnull outer overlaps positional right semi similar
		struct tablesample try_cast tuple unpack verbose`) {
		m[w] = true
	}
	return m
}()

// duckName is a column's name as DuckDB takes it: quoted where reserved.
func duckName(name string) string {
	if duckReserved[name] {
		return `"` + name + `"`
	}
	return name
}

func duckNames(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = duckName(n)
	}
	return strings.Join(out, ", ")
}

// checkPart is a CHECK's text cut at its literals: a quoted string or a
// quoted name, kept as it is, and what lies between, which names columns.
var checkPart = regexp.MustCompile(`'(?:[^']|'')*'|"[^"]*"`)

// checkWord is a bare word of a CHECK, perhaps a column's name, with
// length( before it where it has one.
var checkWord = regexp.MustCompile(`(?i)(\blength\(\s*)?\b([a-z_][a-z0-9_]*)\b`)

// hasNumber is whether a CHECK compares with a number.
var hasNumber = regexp.MustCompile(`\b[0-9]+\b`)

// duckCheck is check, a CHECK on a column of t, as DuckDB reads it: each
// column of t that DuckDB reserves quoted, a time in a CHECK that holds a
// number its epoch_ms, and a blob's length its octet_length. The rest,
// literals and quoted names among it, is as written.
func duckCheck(t record.Table, check string) string {
	types := map[string]record.Type{}
	for _, c := range t.Columns {
		types[c.Name] = c.Type
	}
	numeric := hasNumber.MatchString(checkPart.ReplaceAllString(check, ""))
	var b strings.Builder
	last := 0
	for _, lit := range append(checkPart.FindAllStringIndex(check, -1), []int{len(check), len(check)}) {
		b.WriteString(checkWord.ReplaceAllStringFunc(check[last:lit[0]], func(m string) string {
			parts := checkWord.FindStringSubmatch(m)
			name := parts[2]
			ty, column := types[name]
			switch {
			case !column:
				return m
			case parts[1] != "" && ty == record.Blob:
				return "octet_length(" + duckName(name)
			case ty == record.Time && numeric:
				return parts[1] + "epoch_ms(" + duckName(name) + ")"
			default:
				return parts[1] + duckName(name)
			}
		}))
		b.WriteString(check[lit[0]:lit[1]])
		last = lit[1]
	}
	return b.String()
}

// A Reference is one foreign key as a query: Name, the relation as
// Unenforced names it, and Query, which counts the rows of its table whose
// columns, none of them NULL, name no row of the table it references.
type Reference struct {
	Name  string
	Query string
}

// References are the keys of tables as queries, one per key, in the keys'
// order: what a store that holds no key runs to check its relations, each
// count 0 when every row's parent is there. The SQL reads the same in
// SQLite, PostgreSQL and DuckDB, every name quoted.
func References(tables []record.Table) []Reference {
	var out []Reference
	for _, k := range ForeignKeys(tables) {
		name := k.Table + "(" + strings.Join(k.Columns, ", ") + ") -> " + k.Ref + "(" + strings.Join(k.RefColumns, ", ") + ")"
		set, match := make([]string, len(k.Columns)), make([]string, len(k.Columns))
		for i, c := range k.Columns {
			set[i] = `c."` + c + `" IS NOT NULL`
			match[i] = `p."` + k.RefColumns[i] + `" = c."` + c + `"`
		}
		out = append(out, Reference{Name: name, Query: "SELECT count(*) FROM \"" + k.Table + "\" AS c WHERE " +
			strings.Join(set, " AND ") + " AND NOT EXISTS (SELECT 1 FROM \"" + k.Ref + "\" AS p WHERE " +
			strings.Join(match, " AND ") + ");"})
	}
	return out
}

// renderReferences is References as a file: each one's name as a comment
// line, then its query.
func renderReferences(tables []record.Table) string {
	var b strings.Builder
	for _, r := range References(tables) {
		b.WriteString("-- " + r.Name + "\n" + r.Query + "\n")
	}
	return b.String()
}
