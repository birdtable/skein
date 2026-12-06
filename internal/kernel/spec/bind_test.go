package spec

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The structs Bind fills in these tests have formation's shape: scalars at
// the top, a map of agent tables, an array of [[agent]] tables, a map of
// team pointers, a nested table and a free value.
type bindAgent struct {
	Name  string        `toml:"name"`
	Kind  string        `toml:"kind"`
	Count int           `toml:"count"`
	Tools []string      `toml:"tools"`
	Idle  time.Duration `toml:"idle"`
	Lead  *string       `toml:"lead,omitempty"`
}

type bindTeam struct {
	Lead    string   `toml:"lead"`
	Members []string `toml:"members"`
}

type bindGuards struct {
	Reserve float64 `toml:"account_reserve"`
	Floor   uint8   `toml:"floor"`
}

type bindRoster struct {
	Version  int                  `toml:"version"`
	Name     string               `toml:"name"`
	Cap      uint8                `toml:"cap"`
	Share    float32              `toml:"share"`
	Apply    bool                 `toml:"apply"`
	Agents   map[string]bindAgent `toml:"agents"`
	Agent    []bindAgent          `toml:"agent"`
	Teams    map[string]*bindTeam `toml:"teams"`
	Guards   bindGuards           `toml:"guards"`
	Extra    any                  `toml:"extra"`
	Skip     string               `toml:"-"`
	Untagged string
	hidden   string
}

func vStr(line int, s string) Value  { return Value{Kind: ValueString, Line: line, Str: s} }
func vInt(line int, n int64) Value   { return Value{Kind: ValueInt, Line: line, Int: n} }
func vBool(line int, b bool) Value   { return Value{Kind: ValueBool, Line: line, Bool: b} }
func vFlt(line int, f float64) Value { return Value{Kind: ValueFloat, Line: line, Float: f} }
func vList(line int, items ...Value) Value {
	return Value{Kind: ValueList, Line: line, List: items}
}

// vTbl is a table at line whose entries come in key, value pairs.
func vTbl(line int, kv ...any) Value {
	t := &Table{Line: line}
	for i := 0; i+1 < len(kv); i += 2 {
		t.Set(kv[i].(string), kv[i+1].(Value))
	}
	return Value{Kind: ValueTable, Line: line, Table: t}
}

func vTables(tables ...Value) Value {
	v := Value{Kind: ValueTables}
	for _, t := range tables {
		v.Tables = append(v.Tables, t.Table)
	}
	if len(tables) > 0 {
		v.Line = tables[0].Line
	}
	return v
}

func doc(kv ...any) *Doc {
	d := &Doc{Path: "/acme/skein.toml", Level: "project"}
	d.Root = *vTbl(0, kv...).Table
	return d
}

// A Doc with every kind Bind takes fills the struct whole, with no
// finding, and leaves a field the file does not name as it was.
func TestBind(t *testing.T) {
	t.Parallel()
	d := doc(
		"version", vInt(1, 1),
		"name", vStr(2, "acme"),
		"cap", vInt(3, 12),
		"share", vInt(4, 2), // an integer for a float
		"apply", vBool(5, true),
		"Untagged", vStr(6, "kept by its field's name"),
		"extra", vList(7, vStr(7, "a"), vInt(7, 2), vTbl(7, "k", vBool(7, false))),
		"agents", vTbl(9,
			"hub", vTbl(9, "kind", vStr(10, "hub"), "count", vInt(11, 2), "idle", vStr(12, "90s"), "lead", vStr(13, "operator")),
		),
		"agent", vTables(
			vTbl(15, "name", vStr(16, "builder-2"), "tools", vList(17, vStr(17, "git"), vStr(17, "gh"))),
			vTbl(19, "name", vStr(20, "lead")),
		),
		"teams", vTbl(22, "core", vTbl(22, "lead", vStr(23, "hub"), "members", vList(24, vStr(24, "builder-2")))),
		"guards", vTbl(26, "account_reserve", vFlt(27, 0.95)),
	)
	got := bindRoster{Guards: bindGuards{Floor: 20}, Skip: "default"}
	found, err := Bind(d, &got)
	if err != nil || len(found) != 0 {
		t.Fatalf("Bind = %v, %v; want no finding and no error", found, err)
	}
	operator := "operator"
	want := bindRoster{
		Version: 1, Name: "acme", Cap: 12, Share: 2, Apply: true,
		Untagged: "kept by its field's name",
		Extra:    []any{"a", int64(2), map[string]any{"k": false}},
		Agents:   map[string]bindAgent{"hub": {Kind: "hub", Count: 2, Idle: 90 * time.Second, Lead: &operator}},
		Agent:    []bindAgent{{Name: "builder-2", Tools: []string{"git", "gh"}}, {Name: "lead"}},
		Teams:    map[string]*bindTeam{"core": {Lead: "hub", Members: []string{"builder-2"}}},
		Guards:   bindGuards{Reserve: 0.95, Floor: 20},
		Skip:     "default",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Bind filled\n%+v\nwant\n%+v", got, want)
	}
}

// Every value Bind cannot place is a finding with its path and line: an
// unknown key names the nearest known one, a value of the wrong kind the
// kind wanted and the kind given. The rest of the Doc is still bound.
func TestBindFindings(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		d    *Doc
		want []Finding
		text []string
	}{
		{
			name: "an unknown key, one edit from a known one",
			d:    doc("agents", vTbl(1, "hub", vTbl(1, "knd", vStr(2, "hub")))),
			want: []Finding{{Path: "agents.hub.knd", Line: 2, Nearest: "kind"}},
			text: []string{"agents.hub.knd is not a key skein knows. Did you mean kind?"},
		},
		{
			name: "an unknown key at the top, a prefix of a known one",
			d:    doc("vers", vInt(1, 1)),
			want: []Finding{{Path: "vers", Line: 1, Nearest: "version"}},
			text: []string{"vers is not a key skein knows. Did you mean version?"},
		},
		{
			name: "an unknown key near nothing",
			d:    doc("zzzzzz", vInt(3, 1)),
			want: []Finding{{Path: "zzzzzz", Line: 3}},
			text: []string{"zzzzzz is not a key skein knows"},
		},
		{
			name: "a skipped field and an unexported one are not keys",
			d:    doc("Skip", vStr(1, "x"), "hidden", vStr(2, "x")),
			want: []Finding{{Path: "Skip", Line: 1}, {Path: "hidden", Line: 2}},
			text: []string{"Skip is not a key skein knows", "hidden is not a key skein knows"},
		},
		{
			name: "a key that is not bare, quoted in its path",
			d:    doc("", vInt(1, 1), "agents", vTbl(2, "a.b", vTbl(2, "kind", vInt(3, 1)))),
			want: []Finding{{Path: `""`, Line: 1}, {Path: `agents."a.b".kind`, Line: 3, Want: "string", Got: "integer"}},
			text: []string{`"" is not a key skein knows`, `agents."a.b".kind: an integer given for a string`},
		},
		{
			name: "a string given for an int",
			d:    doc("version", vStr(4, "1")),
			want: []Finding{{Path: "version", Line: 4, Want: "integer", Got: "string"}},
			text: []string{"version: a string given for an integer"},
		},
		{
			name: "an integer past a uint8",
			d:    doc("cap", vInt(5, 300)),
			want: []Finding{{Path: "cap", Line: 5, Want: "integer from 0 to 255", Got: "integer 300"}},
			text: []string{"cap: an integer 300 given for an integer from 0 to 255"},
		},
		{
			name: "a negative integer for a uint8",
			d:    doc("guards", vTbl(6, "floor", vInt(7, -1))),
			want: []Finding{{Path: "guards.floor", Line: 7, Want: "integer from 0 to 255", Got: "integer -1"}},
			text: []string{"guards.floor: an integer -1 given for an integer from 0 to 255"},
		},
		{
			name: "a duration time cannot read",
			d:    doc("agents", vTbl(1, "hub", vTbl(1, "idle", vStr(2, "5 min")))),
			want: []Finding{{Path: "agents.hub.idle", Line: 2, Want: "duration", Got: `"5 min"`}},
			text: []string{`agents.hub.idle: "5 min" given for a duration`},
		},
		{
			name: "a number for a duration, which is a string",
			d:    doc("agents", vTbl(1, "hub", vTbl(1, "idle", vInt(2, 90)))),
			want: []Finding{{Path: "agents.hub.idle", Line: 2, Want: "duration", Got: "integer"}},
			text: []string{"agents.hub.idle: an integer given for a duration"},
		},
		{
			name: "a table for a string",
			d:    doc("name", vTbl(8, "first", vStr(9, "acme"))),
			want: []Finding{{Path: "name", Line: 8, Want: "string", Got: "table"}},
			text: []string{"name: a table given for a string"},
		},
		{
			name: "a list for a table",
			d:    doc("guards", vList(10, vInt(10, 1))),
			want: []Finding{{Path: "guards", Line: 10, Want: "table", Got: "list"}},
			text: []string{"guards: a list given for a table"},
		},
		{
			name: "an array of tables for a map of tables",
			d:    doc("agents", vTables(vTbl(11, "kind", vStr(12, "hub")))),
			want: []Finding{{Path: "agents", Line: 11, Want: "table", Got: "array of tables"}},
			text: []string{"agents: an array of tables given for a table"},
		},
		{
			name: "a string for an array of tables",
			d:    doc("agent", vStr(13, "hub")),
			want: []Finding{{Path: "agent", Line: 13, Want: "array of tables", Got: "string"}},
			text: []string{"agent: a string given for an array of tables"},
		},
		{
			name: "one wrong item of a list, inside an array of tables",
			d:    doc("agent", vTables(vTbl(14, "tools", vList(15, vStr(15, "git"), vInt(16, 1))))),
			want: []Finding{{Path: "agent.0.tools.1", Line: 16, Want: "string", Got: "integer"}},
			text: []string{"agent.0.tools.1: an integer given for a string"},
		},
		{
			name: "a boolean for a float",
			d:    doc("share", vBool(17, true)),
			want: []Finding{{Path: "share", Line: 17, Want: "float", Got: "boolean"}},
			text: []string{"share: a boolean given for a float"},
		},
		{
			name: "findings in file order, deep and shallow",
			d: doc(
				"teams", vTbl(1, "core", vTbl(1, "laed", vStr(2, "hub"))),
				"apply", vStr(3, "yes"),
			),
			want: []Finding{{Path: "teams.core.laed", Line: 2, Nearest: "lead"}, {Path: "apply", Line: 3, Want: "boolean", Got: "string"}},
			text: []string{"teams.core.laed is not a key skein knows. Did you mean lead?", "apply: a string given for a boolean"},
		},
	} {
		var r bindRoster
		found, err := Bind(c.d, &r)
		if err != nil {
			t.Errorf("%s: Bind error %v", c.name, err)
			continue
		}
		if !slices.Equal(found, c.want) {
			t.Errorf("%s: findings\n%+v\nwant\n%+v", c.name, found, c.want)
		}
		if r.Skip != "" || r.hidden != "" {
			t.Errorf("%s: Skip %q, hidden %q; want both untouched", c.name, r.Skip, r.hidden)
		}
		var text []string
		for _, f := range found {
			text = append(text, f.String())
		}
		if !slices.Equal(text, c.text) {
			t.Errorf("%s: says\n%q\nwant\n%q", c.name, text, c.text)
		}
	}
}

// A wrong value leaves the rest of the Doc bound, a key cased otherwise
// still finds its field, as go-toml/v2 reads it, and a pointer whose own
// value was wrong stays nil.
func TestBindSetsTheRest(t *testing.T) {
	t.Parallel()
	d := doc(
		"Version", vInt(1, 3),
		"cap", vStr(2, "many"),
		"name", vStr(3, "acme"),
		"agents", vTbl(4, "hub", vTbl(4, "lead", vInt(5, 1), "kind", vStr(6, "hub"), "nope", vBool(7, true))),
		"teams", vTbl(8, "core", vTbl(8, "lead", vStr(9, "hub"), "size", vInt(10, 3))),
	)
	r := bindRoster{Cap: 7}
	found, err := Bind(d, &r)
	if err != nil || len(found) != 4 {
		t.Fatalf("Bind = %+v, %v; want 4 findings", found, err)
	}
	if r.Version != 3 || r.Name != "acme" || r.Cap != 7 {
		t.Errorf("Version %d, Name %q, Cap %d; want 3, acme, 7 kept", r.Version, r.Name, r.Cap)
	}
	hub := r.Agents["hub"]
	if hub.Kind != "hub" || hub.Lead != nil {
		t.Errorf("agents.hub = %+v; want kind hub and lead nil", hub)
	}
	if core := r.Teams["core"]; core == nil || core.Lead != "hub" {
		t.Errorf("teams.core = %+v; want set, its lead hub, though size is unknown", core)
	}
}

// A missing Doc sets nothing and finds nothing; a target that is not a
// pointer to a struct is the caller's mistake, never a finding.
func TestBindTargets(t *testing.T) {
	t.Parallel()
	missing := &Doc{Path: "/box/machine.toml", Level: "machine", Missing: true}
	missing.Root.Set("version", vInt(1, 9))
	r := bindRoster{Version: 1}
	if found, err := Bind(missing, &r); err != nil || found != nil || r.Version != 1 {
		t.Errorf("missing Doc: %v, %v, Version %d; want nothing found or set", found, err, r.Version)
	}
	if found, err := Bind(nil, &r); err != nil || found != nil {
		t.Errorf("nil Doc: %v, %v; want nothing", found, err)
	}

	var nilRoster *bindRoster
	n := 1
	for name, target := range map[string]any{
		"a struct":           bindRoster{},
		"a nil pointer":      nilRoster,
		"a pointer to int":   &n,
		"nil":                nil,
		"a pointer to a map": &map[string]any{},
	} {
		if _, err := Bind(doc(), target); !errors.Is(err, ErrBindTarget) {
			t.Errorf("%s: error %v, want ErrBindTarget", name, err)
		}
	}
}

// Bind's keys are the keys kernel/nearest reads from the same tags, so the
// nearest key a finding names is one Bind would take.
func TestBindKeysAreNearestKeys(t *testing.T) {
	t.Parallel()
	for _, v := range []any{bindRoster{}, bindAgent{}, bindTeam{}, bindGuards{}} {
		typ := reflect.TypeOf(v)
		var got []string
		for f := range typ.Fields() {
			if name, ok := tomlName(f); ok {
				got = append(got, name)
			}
		}
		slices.Sort(got)
		if want := nearest.Keys(v, nil); !slices.Equal(got, want) {
			t.Errorf("%s: Bind's keys %q, nearest's %q", typ.Name(), got, want)
		}
	}
}
