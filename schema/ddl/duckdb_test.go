package ddl_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// Render(DuckDB, ...) writes every table in DuckDB's own types: a time
// TIMESTAMPTZ, a length of time INTERVAL, a bool BOOLEAN with false or true
// for its default, an amount
// DECIMAL, a list of ids VARCHAR[], a blob BLOB and a free-form field JSON;
// the surrogate key from a sequence made before its table; every name
// DuckDB reserves quoted, in a CHECK too; a CHECK with a number reading a
// time as its milliseconds; and no word of another dialect. Each type of
// the record is written for at least one column, so a type no table uses
// yet is still rendered by the made-up table.
//
// What it costs when this fails: DuckDB refuses the file at its first
// unquoted at or its first STRICT, or takes a time as a plain integer, so
// no store on DuckDB can be made from the record's one definition.
func TestDuckDBRenders(t *testing.T) {
	t.Parallel()
	all, err := ddl.Render(ddl.DuckDB, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{`STRICT`, `WITHOUT\s+ROWID`, `BYTEA`, `IDENTITY`, `DEFERRABLE`, `REFERENCES`, `TEXT`, `INTEGER`, `REAL`, `IN \(0, 1\)`} {
		if regexp.MustCompile(`\b` + word).MatchString(all) {
			t.Errorf("the registry's DuckDB DDL holds %s, another dialect's", word)
		}
	}
	for _, must := range []string{
		"CREATE SEQUENCE IF NOT EXISTS sources_id_seq;\nCREATE TABLE IF NOT EXISTS sources (\n  id BIGINT DEFAULT nextval('sources_id_seq') NOT NULL,",
		`  "at" TIMESTAMPTZ NOT NULL CHECK (epoch_ms("at") BETWEEN 1000000000000 AND 100000000000000),`,
		`  ended_at TIMESTAMPTZ CHECK (ended_at IS NULL OR ended_at >= "at"),`,
		"  disputed BOOLEAN DEFAULT false NOT NULL,",
		"  ok BOOLEAN,",
		"  cost_usd DECIMAL(18, 9),",
		"  decision_ids VARCHAR[],",
		"  every INTERVAL,",
		"  state BLOB NOT NULL CHECK (octet_length(state) <= 262144),",
		"  fields JSON CHECK (length(fields) <= 8192),",
		`  "offset" BIGINT DEFAULT 0 NOT NULL CHECK ("offset" >= 0),`,
		`  "end" VARCHAR,`,
		"  from_day VARCHAR NOT NULL CHECK (from_day GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),",
	} {
		if !strings.Contains(all, must) {
			t.Errorf("the registry's DuckDB DDL lacks %q", must)
		}
	}

	made := record.Table{Name: "zz_marks", Kind: record.Fact, PrimaryKey: []string{"id", "at"},
		Columns: []record.Column{
			{Name: "id", Type: record.Text, Check: "id <> 'at' AND id <> \"end\""},
			{Name: "at", Type: record.Time},
			{Name: "end", Type: record.Integer},
			{Name: "on", Type: record.Bool, Default: new("1")},
			{Name: "amount", Type: record.Decimal, Nullable: true},
			{Name: "ids", Type: record.TextList, Nullable: true},
			{Name: "body", Type: record.Blob, Check: "length(body) < 9 AND length( body ) > 0"},
			{Name: "n", Type: record.Real, Check: "n >= 0"},
			{Name: "doc", Type: record.JSON, Nullable: true},
			{Name: "minute_at", Type: record.Time, Check: "minute_at % 60000 = 0"},
		},
		Indexes: []record.Index{{Name: "zz_marks_end", Columns: []string{"end", "on"}, Unique: true}}}
	got, err := ddl.Render(ddl.DuckDB, []record.Table{made})
	if err != nil {
		t.Fatal(err)
	}
	want := `CREATE TABLE IF NOT EXISTS zz_marks (
  id VARCHAR NOT NULL CHECK (id <> 'at' AND id <> "end"),
  "at" TIMESTAMPTZ NOT NULL,
  "end" BIGINT NOT NULL,
  "on" BOOLEAN DEFAULT true NOT NULL,
  amount DECIMAL(18, 9),
  ids VARCHAR[],
  body BLOB NOT NULL CHECK (octet_length(body) < 9 AND octet_length( body ) > 0),
  n DOUBLE NOT NULL CHECK (n >= 0),
  doc JSON,
  minute_at TIMESTAMPTZ NOT NULL CHECK (epoch_ms(minute_at) % 60000 = 0),
  PRIMARY KEY (id, "at")
);
CREATE UNIQUE INDEX IF NOT EXISTS zz_marks_end ON zz_marks ("end", "on");
`
	if got != want {
		t.Errorf("the made-up table renders\n%s\nwant\n%s", got, want)
	}

	for _, c := range []struct {
		col  record.Column
		want string
	}{
		{record.Column{Name: "b", Type: record.Bool, Default: new("2")}, "not 0 or 1"},
		{record.Column{Name: "w", Type: record.Time, Default: new("0")}, "has a default"},
		{record.Column{Name: "l", Type: record.TextList, Default: new("'[]'")}, "has a default"},
		{record.Column{Name: "u", Type: "uuid"}, `type "uuid"`},
	} {
		bad := record.Table{Name: "zz_bad", Kind: record.Fact, Columns: []record.Column{c.col}}
		if _, err := ddl.Render(ddl.DuckDB, []record.Table{bad}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("column %s: %v, want an error saying %q", c.col.Name, err, c.want)
		}
	}
	again, err := ddl.Render(ddl.DuckDB, record.Tables())
	if err != nil || again != all {
		t.Errorf("two renders differ: %v", err)
	}
}
