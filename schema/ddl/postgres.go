package ddl

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/birdtable/skein/schema/record"
)

// Postgres is the second dialect of the same data:
// what a shared store creates from the definitions SQLite's tables come
// from. Integers are BIGINT, reals DOUBLE PRECISION, blobs BYTEA, and text,
// JSON and a list are TEXT in both dialects, never JSONB: extraction goes
// through the helper views. A time, a length of time, a bool and an amount
// are as SQLite keeps them: BIGINT milliseconds, BIGINT 0 or 1 and DOUBLE
// PRECISION. A table's single integer key named id is a surrogate,
// BIGINT GENERATED ALWAYS AS IDENTITY. No SQLite word is written: no
// STRICT, no WITHOUT ROWID, and a CHECK's GLOB becomes the anchored
// regular expression it means. A column whose name PostgreSQL reserves is
// quoted. Foreign keys are added after every table is made, since a
// REFERENCES may not name a table not yet created, each DEFERRABLE
// INITIALLY DEFERRED. Partial indexes wait for the record to hold them.
var Postgres Dialect = postgres{}

// postgres writes PostgreSQL's statements.
type postgres struct{}

// postgresTypes are the record's types as PostgreSQL names them.
var postgresTypes = map[record.Type]string{
	record.Text:     sqlText,
	record.JSON:     sqlText,
	record.Integer:  sqlBigint,
	record.Real:     "DOUBLE PRECISION",
	record.Blob:     "BYTEA",
	record.Time:     sqlBigint,
	record.Duration: sqlBigint,
	record.Bool:     sqlBigint,
	record.Decimal:  "DOUBLE PRECISION",
	record.TextList: sqlText,
}

// Table is t's CREATE TABLE: each column with its type, an identity for
// the surrogate key, NOT NULL unless it may be unread, its DEFAULT and its
// CHECK, then the key. Its keys come after every table (Keys).
func (postgres) Table(t record.Table, _ []ForeignKey) (string, error) {
	var lines []string
	for _, c := range t.Columns {
		ty, ok := postgresTypes[c.Type]
		if !ok {
			return "", fmt.Errorf("table %s: column %s has type %q, which PostgreSQL is not given", t.Name, c.Name, c.Type)
		}
		line := "  " + pgName(c.Name) + " " + ty
		if surrogate(t, c) {
			if c.Default != nil {
				return "", fmt.Errorf("table %s: the surrogate key %s has a DEFAULT, which an identity cannot", t.Name, c.Name)
			}
			line += " GENERATED ALWAYS AS IDENTITY"
		}
		if !c.Nullable {
			line += notNull
		}
		if c.Default != nil {
			line += " DEFAULT " + *c.Default
		}
		if check := boolCheck(c, pgName(c.Name)); check != "" {
			line += " CHECK (" + pgCheck(check) + ")"
		}
		lines = append(lines, line)
	}
	if len(t.PrimaryKey) > 0 {
		lines = append(lines, "  PRIMARY KEY ("+pgNames(t.PrimaryKey)+")")
	}
	return "CREATE TABLE " + t.Name + " (\n" + strings.Join(lines, ",\n") + "\n);", nil
}

// Index is ix's CREATE INDEX on t, UNIQUE where it is.
func (postgres) Index(t record.Table, ix record.Index) string {
	return createIndex(t, ix, pgNames)
}

// Keys are each of fks as an ALTER TABLE, written once every table is.
func (postgres) Keys(fks []ForeignKey) []string {
	out := make([]string, 0, len(fks))
	for _, k := range fks {
		out = append(out, "ALTER TABLE "+k.Table+" ADD FOREIGN KEY ("+pgNames(k.Columns)+") REFERENCES "+k.Ref+
			" ("+pgNames(k.RefColumns)+") "+deferred+";")
	}
	return out
}

// surrogate is whether c is t's surrogate key: the one column of its key,
// an integer, named id, as sources.id is.
func surrogate(t record.Table, c record.Column) bool {
	return len(t.PrimaryKey) == 1 && t.PrimaryKey[0] == c.Name && c.Name == "id" && c.Type == record.Integer
}

// pgReserved are the words PostgreSQL reserves, which a column may be
// named only quoted (PostgreSQL's SQL Key Words, reserved and reserved
// that can be a function or type).
var pgReserved = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`all analyse analyze and any array as asc asymmetric authorization binary both
		case cast check collate collation column concurrently constraint create cross current_catalog
		current_date current_role current_schema current_time current_timestamp current_user default
		deferrable desc distinct do else end except false fetch for foreign freeze from full grant group
		having ilike in initially inner intersect into is isnull join lateral leading left like limit
		localtime localtimestamp natural not notnull null offset on only or order outer overlaps placing
		primary references returning right select session_user similar some symmetric system_user table
		tablesample then to trailing true union unique user using variadic verbose when where window with`) {
		m[w] = true
	}
	return m
}()

// pgName is a column's name as PostgreSQL takes it: quoted where reserved.
func pgName(name string) string {
	if pgReserved[name] {
		return `"` + name + `"`
	}
	return name
}

func pgNames(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = pgName(n)
	}
	return strings.Join(out, ", ")
}

// globCheck is a CHECK's "column GLOB 'pattern'".
var globCheck = regexp.MustCompile(`(?i)\b([a-z_][a-z0-9_]*)\s+GLOB\s+'((?:[^']|'')*)'`)

// pgCheck is a CHECK as PostgreSQL reads it: each GLOB the anchored,
// case-sensitive regular expression it means, the rest as written.
func pgCheck(check string) string {
	return globCheck.ReplaceAllStringFunc(check, func(m string) string {
		parts := globCheck.FindStringSubmatch(m)
		return parts[1] + " ~ '^" + globRegex(parts[2]) + "$'"
	})
}

// globRegex is a GLOB pattern as a regular expression: * any run, ? any
// one character, a [...] set as it is, and every other character itself.
func globRegex(glob string) string {
	var b strings.Builder
	inSet := false
	for _, r := range glob {
		switch {
		case inSet:
			b.WriteRune(r)
			inSet = r != ']'
		case r == '[':
			b.WriteRune(r)
			inSet = true
		case r == '*':
			b.WriteString(".*")
		case r == '?':
			b.WriteString(".")
		case strings.ContainsRune(`.^$+(){}|\`, r):
			b.WriteRune('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// boolCheck is c's CHECK, name being c's name as the dialect writes it:
// for a bool in a dialect with no boolean, that it is 0 or 1; for any
// other column, the record's own.
func boolCheck(c record.Column, name string) string {
	if c.Type == record.Bool {
		return name + " IN (0, 1)"
	}
	return c.Check
}
