package compat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// pgOld is testdata/ddl_old.sql as PostgreSQL writes it: BIGINT for
// INTEGER, an identity for the surrogate key, a reserved name quoted, no
// STRICT, and the foreign key added after the tables.
const pgOld = `-- The old version, in PostgreSQL.
CREATE TABLE ledger (
  machine TEXT NOT NULL,
  seq BIGINT NOT NULL,
  at BIGINT NOT NULL,
  agent TEXT,
  action TEXT NOT NULL,
  class TEXT NOT NULL DEFAULT 'full' CHECK (class IN ('full', 'redacted')),
  source_id BIGINT NOT NULL,
  PRIMARY KEY (machine, seq)
);
CREATE INDEX ledger_agent ON ledger (agent, at);

CREATE TABLE notes (
  id TEXT NOT NULL,
  body TEXT,
  PRIMARY KEY (id)
);

CREATE TABLE sources (
  id BIGINT GENERATED ALWAYS AS IDENTITY NOT NULL,
  path TEXT,
  "offset" BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (id)
);

ALTER TABLE ledger ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;

CREATE VIEW actions_v AS
  SELECT l.machine, l.seq, l.action AS what, count(*) n
    FROM ledger l
   GROUP BY l.machine, l.seq, l.action;
`

// bases are the old version in each dialect.
func bases(t *testing.T) map[Dialect]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "ddl_old.sql"))
	if err != nil {
		t.Fatal(err)
	}
	return map[Dialect]string{SQLite: string(b), PostgreSQL: pgOld}
}

// editSQL is base with each old text in turn replaced by the new one after
// it.
func editSQL(t *testing.T, base string, pairs []string) string {
	t.Helper()
	for i := 0; i+1 < len(pairs); i += 2 {
		if !strings.Contains(base, pairs[i]) {
			t.Fatalf("the base holds no %q", pairs[i])
		}
		base = strings.Replace(base, pairs[i], pairs[i+1], 1)
	}
	return base
}

// reformat is src in lower case, on one line, with a comment between two
// of its words: what a reader sees as the same statements.
func reformat(src string) string {
	var lines []string
	for l := range strings.Lines(src) {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "--") {
			lines = append(lines, l)
		}
	}
	return strings.Replace(strings.ToLower(strings.Join(lines, " ")), "create table notes", "create /* kept */ table notes", 1)
}

// #2762: SQL classes each difference between two versions of the DDL, in
// both dialects, for a reader of the tables and views: a column removed,
// retyped or made NOT NULL, a key changed, a view's column dropped or
// moved break it; a new nullable column, a new table, a column added at
// the end of a view's widen. Spacing, case and comments are no change.
//
// What it costs when this fails: the freeze passes a change that fails a
// third party's query on the record, or holds back one that only adds.
func TestSQL(t *testing.T) {
	t.Parallel()
	const newTable = "\nCREATE TABLE prices (\n  model TEXT NOT NULL,\n  PRIMARY KEY (model)\n);\n"
	cases := []struct {
		name  string
		edits []string             // for both dialects
		only  map[Dialect][]string // for one dialect, in place of edits
		fn    func(string) string
		want  []string // each change as "class pointer: kind"
	}{
		{name: "the same"},
		{name: "spaced, cased and commented otherwise", fn: reformat},
		{name: "a column removed", edits: []string{"  agent TEXT,\n", ""},
			want: []string{"breaking /tables/ledger/columns/agent: removed"}},
		{name: "a column retyped", edits: []string{"agent TEXT,", "agent INTEGER,"},
			want: []string{"breaking /tables/ledger/columns/agent/type: retyped"}},
		{name: "a column made NOT NULL without a default", edits: []string{"agent TEXT,", "agent TEXT NOT NULL,"},
			want: []string{"breaking /tables/ledger/columns/agent/nullable: made NOT NULL"}},
		{name: "a column made NOT NULL with a default", edits: []string{"agent TEXT,", "agent TEXT NOT NULL DEFAULT 'none',"},
			want: []string{"additive /tables/ledger/columns/agent/default: default added", "breaking /tables/ledger/columns/agent/nullable: made NOT NULL"}},
		{name: "a column made nullable", edits: []string{"action TEXT NOT NULL,", "action TEXT,"},
			want: []string{"additive /tables/ledger/columns/action/nullable: made nullable"}},
		{name: "a new nullable column", edits: []string{"agent TEXT,", "agent TEXT,\n  run_id TEXT,"},
			want: []string{"additive /tables/ledger/columns/run_id: added"}},
		{name: "a new NOT NULL column without a default", edits: []string{"agent TEXT,", "agent TEXT,\n  run_id TEXT NOT NULL,"},
			want: []string{"breaking /tables/ledger/columns/run_id: added, NOT NULL without a default"}},
		{name: "a new NOT NULL column with a default", edits: []string{"agent TEXT,", "agent TEXT,\n  region TEXT NOT NULL DEFAULT 'eu',"},
			want: []string{"additive /tables/ledger/columns/region: added"}},
		{name: "a new table", fn: func(s string) string { return s + newTable },
			want: []string{"additive /tables/prices: added"}},
		{name: "a table removed", fn: func(s string) string {
			start := strings.Index(s, "CREATE TABLE notes")
			return s[:start] + s[start+strings.Index(s[start:], ";")+1:]
		}, want: []string{"breaking /tables/notes: removed"}},
		{name: "a key changed", edits: []string{"PRIMARY KEY (machine, seq)", "PRIMARY KEY (machine, seq, at)"},
			want: []string{"breaking /tables/ledger/key: key changed"}},
		{name: "a check added", edits: []string{"path TEXT,", "path TEXT CHECK (path <> ''),"},
			want: []string{"breaking /tables/sources/columns/path/check: added"}},
		{name: "a check dropped", edits: []string{" CHECK (class IN ('full', 'redacted'))", ""},
			want: []string{"additive /tables/ledger/columns/class/check: dropped"}},
		{name: "a check changed, even to allow more, since its expression is not judged", edits: []string{"('full', 'redacted')", "('full', 'redacted', 'hash')"},
			want: []string{"breaking /tables/ledger/columns/class/check: changed"}},
		{name: "a default changed", edits: []string{"DEFAULT 'full'", "DEFAULT 'redacted'"},
			want: []string{"additive /tables/ledger/columns/class/default: default changed"}},
		{name: "a default dropped from a NOT NULL column", edits: []string{" DEFAULT 'full'", ""},
			want: []string{"breaking /tables/ledger/columns/class/default: default dropped"}},
		{name: "a foreign key dropped", only: map[Dialect][]string{
			SQLite:     {",\n  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED", ""},
			PostgreSQL: {"ALTER TABLE ledger ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;", ""},
		}, want: []string{"additive /tables/ledger/constraints: constraint dropped"}},
		{name: "a unique constraint added", edits: []string{"  PRIMARY KEY (id)\n);", "  PRIMARY KEY (id),\n  UNIQUE (body)\n);"},
			only: map[Dialect][]string{SQLite: {"  PRIMARY KEY (id)\n) STRICT;\n\nCREATE TABLE sources", "  PRIMARY KEY (id),\n  UNIQUE (body)\n) STRICT;\n\nCREATE TABLE sources"}},
			want: []string{"breaking /tables/notes/constraints: constraint added"}},
		{name: "a unique index added", fn: func(s string) string { return s + "\nCREATE UNIQUE INDEX ledger_at ON ledger (at);\n" },
			want: []string{"breaking /indexes/ledger_at: unique index added"}},
		{name: "an index added", fn: func(s string) string { return s + "\nCREATE INDEX ledger_at ON ledger (at);\n" },
			want: []string{"additive /indexes/ledger_at: added"}},
		{name: "an index dropped", edits: []string{"CREATE INDEX ledger_agent ON ledger (agent, at);", ""},
			want: []string{"additive /indexes/ledger_agent: dropped"}},
		{name: "a view's column dropped", edits: []string{"l.action AS what, ", ""},
			want: []string{"breaking /views/actions_v/columns/what: removed"}},
		{name: "a view's columns reordered", edits: []string{"SELECT l.machine, l.seq,", "SELECT l.seq, l.machine,"},
			want: []string{"breaking /views/actions_v/columns: reordered"}},
		{name: "a view's column renamed", edits: []string{"AS what", "AS verb"},
			want: []string{"additive /views/actions_v/columns/verb: added", "breaking /views/actions_v/columns/what: removed"}},
		{name: "a column added at the end of a view's", edits: []string{"count(*) n", "count(*) n, max(l.at) AS last_at"},
			want: []string{"additive /views/actions_v/columns/last_at: added"}},
		{name: "a column put between a view's", edits: []string{"l.seq,", "l.seq, l.agent,"},
			want: []string{"breaking /views/actions_v/columns: reordered", "additive /views/actions_v/columns/agent: added"}},
		{name: "a view redefined, its columns the same", edits: []string{"FROM ledger l\n", "FROM ledger l WHERE l.action <> 'queued'\n"},
			want: []string{"additive /views/actions_v/select: redefined"}},
		{name: "a view removed", edits: []string{"CREATE VIEW actions_v AS", "CREATE VIEW actions_by_seq_v AS"},
			want: []string{"additive /views/actions_by_seq_v: added", "breaking /views/actions_v: removed"}},
	}
	for d, base := range bases(t) {
		for _, c := range cases {
			t.Run(string(d)+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				next := base
				if e, ok := c.only[d]; ok {
					next = editSQL(t, next, e)
				} else {
					next = editSQL(t, next, c.edits)
				}
				if c.fn != nil {
					next = c.fn(next)
				}
				v, err := SQL(d, []byte(base), []byte(next))
				if err != nil {
					t.Fatal(err)
				}
				var got []string
				for _, ch := range v.Changes {
					got = append(got, string(ch.Class)+" "+ch.Pointer+": "+ch.Kind)
				}
				if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
					t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
				}
				if wantBreaking := strings.Contains("\n"+strings.Join(c.want, "\n"), "\nbreaking"); v.Breaking() != wantBreaking {
					t.Errorf("Breaking() is %v", v.Breaking())
				}
			})
		}
	}
}

// The two files in testdata: the same statements spaced, cased, quoted
// and commented otherwise, a nullable column and a table added. The
// verdict is the two additions alone, each with its values.
func TestSQLReadsAWholeFile(t *testing.T) {
	t.Parallel()
	old, err := os.ReadFile(filepath.Join("testdata", "ddl_old.sql"))
	if err != nil {
		t.Fatal(err)
	}
	next, err := os.ReadFile(filepath.Join("testdata", "ddl_new.sql"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := SQL(SQLite, old, next)
	if err != nil {
		t.Fatal(err)
	}
	want := `additive /tables/ledger/columns/run_id: added (none -> "TEXT")
additive /tables/prices: added (none -> ["model","from_day"])`
	if v.String() != want || v.Breaking() {
		t.Errorf("got:\n%s\nwant:\n%s", v, want)
	}
}

// Names and types are read as each dialect reads them: SQLite's names are
// one in any case, quoted or not, and its INT is not its INTEGER (only an
// INTEGER key is the row's id); PostgreSQL folds an unquoted name, keeps a
// quoted one's case, and reads int8 as bigint.
func TestSQLDialects(t *testing.T) {
	t.Parallel()
	cases := []struct {
		d         Dialect
		old, next string
		want      string
	}{
		{SQLite, `CREATE TABLE t (a TEXT);`, `CREATE TABLE T ("A" TEXT);`, "no change"},
		{SQLite, `CREATE TABLE t (a INTEGER);`, `CREATE TABLE t (a INT);`, `breaking /tables/t/columns/a/type: retyped ("INTEGER" -> "INT")`},
		{SQLite, `CREATE TABLE t (a TEXT) STRICT;`, `CREATE TABLE t (a TEXT) STRICT, WITHOUT ROWID;`, `breaking /tables/t/options: option added (none -> "without rowid")`},
		{SQLite, `CREATE TABLE t (a TEXT) STRICT;`, `CREATE TABLE t (a TEXT);`, `additive /tables/t/options: option dropped ("strict" -> none)`},
		{SQLite, `CREATE TABLE t (a TEXT);`, `CREATE TABLE t (a TEXT, id INTEGER NOT NULL, PRIMARY KEY (id));`,
			"additive /tables/t/columns/id: added (none -> \"INTEGER\")\nbreaking /tables/t/key: key changed (none -> [\"id\"])"},
		{PostgreSQL, `CREATE TABLE t (a TEXT);`, `CREATE TABLE T ("a" TEXT);`, "no change"},
		{PostgreSQL, `CREATE TABLE t (a TEXT);`, `CREATE TABLE t ("A" TEXT);`,
			"additive /tables/t/columns/A: added (none -> \"TEXT\")\nbreaking /tables/t/columns/a: removed (\"TEXT\" -> none)"},
		{PostgreSQL, `CREATE TABLE t (a BIGINT, b DOUBLE PRECISION, c VARCHAR(8));`, `CREATE TABLE t (a int8, b float8, c character varying(8));`, "no change"},
		{PostgreSQL, `CREATE TABLE t (a BIGINT NOT NULL);`, `CREATE TABLE t (a BIGINT NOT NULL, id BIGINT GENERATED ALWAYS AS IDENTITY NOT NULL);`,
			`additive /tables/t/columns/id: added (none -> "BIGINT")`},
	}
	for _, c := range cases {
		v, err := SQL(c.d, []byte(c.old), []byte(c.next))
		if err != nil {
			t.Errorf("%s %s: %v", c.d, c.next, err)
			continue
		}
		if v.String() != c.want {
			t.Errorf("%s %s:\ngot:\n%s\nwant:\n%s", c.d, c.next, v, c.want)
		}
	}
}

// What it does not read it refuses, naming the side and the statement:
// an unread statement would be a change unseen. A PostgreSQL DO block is
// read as the one statement it guards, and refused in any other shape.
func TestSQLRefusesWhatItDoesNotRead(t *testing.T) {
	t.Parallel()
	const ok = `CREATE TABLE t (a TEXT);`
	for _, c := range []struct {
		d               Dialect
		old, next, want string
	}{
		{SQLite, `DROP TABLE t;`, ok, "the old DDL: statement 1 (drop table t): a statement it does not read"},
		{SQLite, ok, ok + ` CREATE TABLE t (b TEXT);`, "the new DDL: statement 2 (create table t (): table t is created twice"},
		{SQLite, ok, `CREATE TABLE t (a TEXT WIBBLE);`, ""},
		{SQLite, ok, `CREATE TABLE t (a TEXT NOT NULL ON CONFLICT FAIL);`, `column a: "on conflict fail", which it does not read`},
		{PostgreSQL, ok, `ALTER TABLE u ADD FOREIGN KEY (a) REFERENCES t (a);`, "table u is altered before it is created"},
		{PostgreSQL, ok, `CREATE TABLE t (a TEXT /* open`, "is never closed"},
		{PostgreSQL, ok, ok + ` DO $$ BEGIN PERFORM 1; END $$;`, "a DO block it does not read"},
		{PostgreSQL, ok, ok + ` DO 'BEGIN END';`, "a DO block that is not dollar-quoted"},
		{PostgreSQL, ok, ok + ` DO $k$ BEGIN END;`, "a dollar-quoted string at byte 28 is never closed"},
		{PostgreSQL, ok, ok + " DO $$ BEGIN IF NOT EXISTS (SELECT 1 WHERE (1 = 1)) THEN ALTER TABLE t ADD COLUMN b TEXT; END IF; END $$;", ""},
		{Dialect("mysql"), ok, ok, `the dialect "mysql" is neither "sqlite" nor "postgresql"`},
	} {
		_, err := SQL(c.d, []byte(c.old), []byte(c.next))
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.next, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.next, err, c.want)
		}
	}
}

// The record's own DDL, every table in both dialects and every view as
// each dialect runs it, reads whole: no statement is refused, the same
// text is no change, and each view's columns are the ones it says it
// returns.
//
// What it costs when this fails: the freeze cannot read the schema it
// freezes, or reads a view's columns otherwise than its readers do.
func TestSQLReadsTheRecord(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		d       Dialect
		dialect ddl.Dialect
	}{{SQLite, ddl.SQLite}, {PostgreSQL, ddl.Postgres}} {
		src, err := ddl.Render(c.dialect, record.Tables())
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range record.Views() {
			body, err := ddl.RenderJSON(c.dialect, v.SQL)
			if err != nil {
				t.Fatal(err)
			}
			src += "CREATE VIEW " + v.Name + " AS\n" + body + ";\n"
		}
		if v, err := SQL(c.d, []byte(src), []byte(src)); err != nil || len(v.Changes) > 0 {
			t.Fatalf("%s: %v %v", c.d, err, v)
		}
		m, err := readSQL(c.d, src)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.tables) != len(record.Tables()) {
			t.Errorf("%s: %d tables read of %d", c.d, len(m.tables), len(record.Tables()))
		}
		for _, v := range record.Views() {
			if got := strings.Join(m.views[v.Name].columns, ", "); got != strings.Join(v.Returns, ", ") {
				t.Errorf("%s: view %s returns\n%s\nwant\n%s", c.d, v.Name, got, strings.Join(v.Returns, ", "))
			}
		}
	}
}
