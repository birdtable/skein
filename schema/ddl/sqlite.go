package ddl

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/schema/record"
)

// SQLite is the embedded store's dialect, as the store's own
// driver runs it (modernc's SQLite 3.53.4 today). Every table is STRICT,
// so a value of another type is refused, and WITHOUT ROWID where its key
// is more than one column, so the key is the table's own order and no
// hidden integer id is kept beside it. Text and JSON are TEXT; times are
// INTEGER milliseconds, as the record's columns say. A table's foreign
// keys are lines of its CREATE TABLE, checked at commit, and checked at
// all only where the connection turns foreign_keys on, as the index's does.
var SQLite Dialect = sqlite{}

// sqlite writes SQLite's statements.
type sqlite struct{}

// sqliteTypes are the record's types as SQLite's STRICT tables name them.
var sqliteTypes = map[record.Type]string{
	record.Text:    "TEXT",
	record.JSON:    "TEXT",
	record.Integer: "INTEGER",
	record.Real:    "REAL",
	record.Blob:    "BLOB",
}

// Table is t's CREATE TABLE: each column with its type, NOT NULL unless
// it may be unread, its DEFAULT and its CHECK as written, then the key,
// then each of fks.
func (sqlite) Table(t record.Table, fks []ForeignKey) (string, error) {
	var lines []string
	for _, c := range t.Columns {
		ty, ok := sqliteTypes[c.Type]
		if !ok {
			return "", fmt.Errorf("table %s: column %s has type %q, which SQLite is not given", t.Name, c.Name, c.Type)
		}
		line := "  " + c.Name + " " + ty
		if !c.Nullable {
			line += " NOT NULL"
		}
		if c.Default != nil {
			line += " DEFAULT " + *c.Default
		}
		if c.Check != "" {
			line += " CHECK (" + c.Check + ")"
		}
		lines = append(lines, line)
	}
	if len(t.PrimaryKey) > 0 {
		lines = append(lines, "  PRIMARY KEY ("+strings.Join(t.PrimaryKey, ", ")+")")
	}
	for _, k := range fks {
		lines = append(lines, "  FOREIGN KEY ("+strings.Join(k.Columns, ", ")+") REFERENCES "+k.Ref+
			" ("+strings.Join(k.RefColumns, ", ")+") "+deferred)
	}
	options := " STRICT"
	if len(t.PrimaryKey) > 1 {
		options += ", WITHOUT ROWID"
	}
	return "CREATE TABLE " + t.Name + " (\n" + strings.Join(lines, ",\n") + "\n)" + options + ";", nil
}

// Index is ix's CREATE INDEX on t, UNIQUE where it is.
func (sqlite) Index(t record.Table, ix record.Index) string {
	unique := ""
	if ix.Unique {
		unique = "UNIQUE "
	}
	return "CREATE " + unique + "INDEX " + ix.Name + " ON " + t.Name + " (" + strings.Join(ix.Columns, ", ") + ");"
}

// Keys are none: SQLite cannot add a key to a table it has made, so each
// is in its table's CREATE TABLE.
func (sqlite) Keys([]ForeignKey) []string { return nil }
