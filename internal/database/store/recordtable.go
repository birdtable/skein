//go:build cgo

package store

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// recordTable is the CREATE TABLE of the record's table name, as schema/ddl
// renders it for DuckDB through go-sql, made only where it is missing: a
// table that already exists is kept as it is, and a column the record adds
// later is a migration, not made here. A table that renders as more than its
// one CREATE TABLE, with a sequence or an index, is refused: a step that
// makes a live table runs one statement for it.
func recordTable(name string) (string, error) {
	for _, t := range record.Tables() {
		if t.Name != name {
			continue
		}
		s, err := ddl.Render(ddl.DuckDB, []record.Table{t})
		if err != nil {
			return "", err
		}
		s = strings.TrimSpace(s)
		if !strings.HasPrefix(s, "CREATE TABLE IF NOT EXISTS "+t.Name+" (") || strings.Count(s, "CREATE ") != 1 {
			return "", fmt.Errorf("the record's table %s renders as more than one CREATE TABLE: %.60q", t.Name, s)
		}
		return s, nil
	}
	return "", fmt.Errorf("the record holds no table %s", name)
}
