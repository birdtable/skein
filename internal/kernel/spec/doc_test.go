package spec

import (
	"slices"
	"testing"
)

// roster is the Doc a reader hands on for this skein.toml:
//
//	1  version = 1
//	2  "example.com" = "box"
//	3
//	4  [agents.hub]
//	5  kind = "hub"
//	6  count = 2
//	7
//	8  [[agent]]
//	9  name = "builder-2"
//	10 tools = [
//	11   "git",
//	12   "gh",
//	13 ]
//	14
//	15 [[agent]]
//	16 name = "lead"
//	17 since = 2026-10-21
func roster() *Doc {
	hub := &Table{Line: 4}
	hub.Set("kind", Value{Kind: ValueString, Line: 5, Str: "hub"})
	hub.Set("count", Value{Kind: ValueInt, Line: 6, Int: 2})
	agents := &Table{Line: 4}
	agents.Set("hub", Value{Kind: ValueTable, Line: 4, Table: hub})

	builder := &Table{Line: 8}
	builder.Set("name", Value{Kind: ValueString, Line: 9, Str: "builder-2"})
	builder.Set("tools", Value{Kind: ValueList, Line: 10, List: []Value{
		{Kind: ValueString, Line: 11, Str: "git"},
		{Kind: ValueString, Line: 12, Str: "gh"},
	}})
	lead := &Table{Line: 15}
	lead.Set("name", Value{Kind: ValueString, Line: 16, Str: "lead"})
	lead.Set("since", Value{Kind: ValueDatetime, Line: 17, Str: "2026-10-21"})

	d := &Doc{Path: "/acme/skein.toml", Level: "project"}
	d.Root.Set("version", Value{Kind: ValueInt, Line: 1, Int: 1})
	d.Root.Set("example.com", Value{Kind: ValueString, Line: 2, Str: "box"})
	d.Root.Set("agents", Value{Kind: ValueTable, Line: 4, Table: agents})
	d.Root.Set("agent", Value{Kind: ValueTables, Line: 8, Tables: []*Table{builder, lead}})
	return d
}

// A Doc answers a dotted path with the value and the line it is on, inside
// nested tables, arrays of tables and lists alike, and answers false, never
// a zero value taken for set, where the path leads nowhere.
func TestDoc(t *testing.T) {
	t.Parallel()
	d := roster()
	for _, c := range []struct {
		path string
		kind ValueKind
		line int
		str  string
		num  int64
	}{
		{"version", ValueInt, 1, "", 1},
		{"agents", ValueTable, 4, "", 0},
		{"agents.hub", ValueTable, 4, "", 0},
		{"agents.hub.kind", ValueString, 5, "hub", 0},
		{"agents.hub.count", ValueInt, 6, "", 2},
		{"agent", ValueTables, 8, "", 0},
		{"agent.0", ValueTable, 8, "", 0},
		{"agent.0.name", ValueString, 9, "builder-2", 0},
		{"agent.0.tools", ValueList, 10, "", 0},
		{"agent.0.tools.1", ValueString, 12, "gh", 0},
		{"agent.1", ValueTable, 15, "", 0},
		{"agent.1.name", ValueString, 16, "lead", 0},
		{"agent.1.since", ValueDatetime, 17, "2026-10-21", 0},
	} {
		v, ok := d.Lookup(c.path)
		if !ok {
			t.Errorf("Lookup(%q): not found", c.path)
			continue
		}
		if v.Kind != c.kind || v.Line != c.line || v.Str != c.str || v.Int != c.num {
			t.Errorf("Lookup(%q) = %s line %d %q %d, want %s line %d %q %d",
				c.path, v.Kind, v.Line, v.Str, v.Int, c.kind, c.line, c.str, c.num)
		}
	}

	for _, path := range []string{
		"",
		"nothing",
		"agents.hub.kind.more", // past a scalar
		"agents.lead",
		"agent.2",           // past the end
		"agent.name",        // an array of tables takes an index
		"agent.+1.name",     // digits only
		"agent.-0.name",     // digits only
		"agent.0.tools.2",   // past the end of a list
		"agent.0.tools.x",   // a list takes an index
		"agent..name",       // an empty part
		"example.com",       // a quoted key with a dot is one key, reached by Get
		"agent.0.name.0",    // a string is not a list
		"agent.01x",         // not a number
		"agents.hub.count.", // a trailing dot
	} {
		if v, ok := d.Lookup(path); ok {
			t.Errorf("Lookup(%q) = %s line %d, want not found", path, v.Kind, v.Line)
		}
	}

	if v, ok := d.Root.Get("example.com"); !ok || v.Str != "box" || v.Line != 2 {
		t.Errorf(`Root.Get("example.com") = %q line %d %v, want "box" line 2`, v.Str, v.Line, ok)
	}
}

// A Table lists its keys in the order the file wrote them, and Set keeps a
// key where it first stood.
func TestDocKeysInFileOrder(t *testing.T) {
	t.Parallel()
	d := roster()
	if got, want := d.Root.Keys(), []string{"version", "example.com", "agents", "agent"}; !slices.Equal(got, want) {
		t.Fatalf("Root.Keys() = %q, want %q", got, want)
	}
	builder, _ := d.Lookup("agent.0")
	if got, want := builder.Table.Keys(), []string{"name", "tools"}; !slices.Equal(got, want) {
		t.Fatalf("agent.0 keys = %q, want %q", got, want)
	}

	d.Root.Set("version", Value{Kind: ValueInt, Line: 1, Int: 2})
	if got := d.Root.Keys()[0]; got != "version" {
		t.Fatalf("after Set, first key = %q, want version still first", got)
	}
	if v, _ := d.Lookup("version"); v.Int != 2 {
		t.Fatalf("after Set, version = %d, want 2", v.Int)
	}
}

// A file that is not there is a Doc with Missing set: it names its path and
// level, and holds no key, even one its Root was given.
func TestDocMissingHoldsNothing(t *testing.T) {
	t.Parallel()
	d := &Doc{Path: "/box/machine.toml", Level: "machine", Missing: true}
	d.Root.Set("cap", Value{Kind: ValueInt, Line: 1, Int: 9})
	if v, ok := d.Lookup("cap"); ok {
		t.Fatalf("Lookup on a missing Doc = %s line %d, want not found", v.Kind, v.Line)
	}

	var none *Doc
	if _, ok := none.Lookup("cap"); ok {
		t.Fatal("Lookup on a nil Doc found a value")
	}
	var nt *Table
	if _, ok := nt.Get("cap"); ok || nt.Keys() != nil {
		t.Fatal("a nil Table holds a key")
	}
}

// The zero Value is ValueAbsent, and every kind has a name a finding can
// print.
func TestDocKindsAreNamed(t *testing.T) {
	t.Parallel()
	var v Value
	if v.Kind != ValueAbsent {
		t.Fatalf("zero Value's kind = %s, want absent", v.Kind)
	}
	seen := map[string]bool{}
	for k := ValueAbsent; k <= ValueTables; k++ {
		name := k.String()
		if name == "" || seen[name] {
			t.Errorf("kind %d: name %q empty or repeated", int(k), name)
		}
		seen[name] = true
	}
	if got := ValueKind(99).String(); got != "kind(99)" {
		t.Errorf("ValueKind(99) = %q, want kind(99)", got)
	}
}
