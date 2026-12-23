package spec

import (
	"strconv"
	"strings"
)

// A Doc is one config file as its reader read it, carried to the domain
// with every key's line and no TOML library behind it (7.5, P5): where it
// is, the level it sets, and its tables in file order.
//
// A file that is not there is a Doc too, with Missing set and no keys: a
// machine with no machine.toml has no machine level, and that is a value,
// never an error.
type Doc struct {
	Path string
	// Level is the level's name as config says it: machine, project,
	// kind or agent.
	Level   string
	Missing bool
	Root    Table
}

// A ValueKind is what a Value holds.
type ValueKind int

// The kinds. ValueAbsent is the zero Value's, what Lookup answers for a
// key no file set.
const (
	ValueAbsent ValueKind = iota
	ValueString
	ValueInt
	ValueFloat
	ValueBool
	// ValueDatetime is a date or a time as the file wrote it, in Str: the
	// reader checked it, and what it means is the binder's to say.
	ValueDatetime
	ValueList
	ValueTable
	ValueTables
)

// String names the kind as a finding says it: "integer", "table".
func (k ValueKind) String() string {
	kindNames := [...]string{"absent", "string", "integer", "float", "boolean", "datetime", "list", "table", "array of tables"}
	if k < 0 || int(k) >= len(kindNames) {
		return "kind(" + strconv.Itoa(int(k)) + ")"
	}
	return kindNames[k]
}

// A Value is one value of a Doc and the line it is on, 1 for the first.
// Kind says which field holds it. A scalar's or a list's line is its
// key's, a list item's its own, a table's its header's (or, for one
// opened only by a deeper header, the first header that opened it), and
// an array of tables' its first header's.
type Value struct {
	Kind   ValueKind
	Line   int
	Str    string // ValueString and ValueDatetime
	Int    int64
	Float  float64
	Bool   bool
	List   []Value
	Table  *Table
	Tables []*Table
}

// A Table is one table's keys in the order the file wrote them, and the
// line of its header, 0 for a Doc's root. Header is whether a [header] or
// [[header]] of its own opened it, rather than an inline table, a dotted key
// or a deeper table's header. Inline is whether key = { } wrote it whole; a
// table neither opened nor inline is one a dotted key or a deeper header
// made on its way.
type Table struct {
	Line    int
	Header  bool
	Inline  bool
	Entries []Entry
}

// An Entry is one key of a Table and its value.
type Entry struct {
	Key   string
	Value Value
}

// Get answers the value key holds in t, the key whole: a key with a dot
// in it, quoted in the file, is one key here.
func (t *Table) Get(key string) (Value, bool) {
	if t == nil {
		return Value{}, false
	}
	for _, e := range t.Entries {
		if e.Key == key {
			return e.Value, true
		}
	}
	return Value{}, false
}

// Set gives key the value v: in its place when t holds it, at the end
// when it does not, so a reader that sets keys as it meets them keeps
// the file's order.
func (t *Table) Set(key string, v Value) {
	for i := range t.Entries {
		if t.Entries[i].Key == key {
			t.Entries[i].Value = v
			return
		}
	}
	t.Entries = append(t.Entries, Entry{Key: key, Value: v})
}

// Keys lists t's keys in file order.
func (t *Table) Keys() []string {
	if t == nil {
		return nil
	}
	keys := make([]string, len(t.Entries))
	for i, e := range t.Entries {
		keys[i] = e.Key
	}
	return keys
}

// Lookup answers the value at a dotted path, "agents.hub.kind", and its
// line. A part that meets an array of tables or a list is an index, from
// 0: "agent.1.name" is the second [[agent]]'s name. A key with a dot in it
// is reached by Get on its table. A missing Doc, a key no table holds, an
// index past the end or a part that runs on past a scalar answers false.
func (d *Doc) Lookup(path string) (Value, bool) {
	if d == nil || d.Missing || path == "" {
		return Value{}, false
	}
	cur := Value{Kind: ValueTable, Table: &d.Root}
	for part := range strings.SplitSeq(path, ".") {
		next, ok := step(cur, part)
		if !ok {
			return Value{}, false
		}
		cur = next
	}
	return cur, true
}

// step goes one part down from v.
func step(v Value, part string) (Value, bool) {
	switch v.Kind {
	case ValueTable:
		return v.Table.Get(part)
	case ValueTables:
		i, ok := index(part, len(v.Tables))
		if !ok || v.Tables[i] == nil {
			return Value{}, false
		}
		return Value{Kind: ValueTable, Line: v.Tables[i].Line, Table: v.Tables[i]}, true
	case ValueList:
		i, ok := index(part, len(v.List))
		if !ok {
			return Value{}, false
		}
		return v.List[i], true
	case ValueAbsent, ValueString, ValueInt, ValueFloat, ValueBool, ValueDatetime:
		// nothing is below a scalar
	}
	return Value{}, false
}

// index reads part as an index below n: digits only, so "+1" and "-0"
// are keys, never indexes.
func index(part string, n int) (int, bool) {
	if part == "" || strings.TrimLeft(part, "0123456789") != "" {
		return 0, false
	}
	i, err := strconv.Atoi(part)
	if err != nil || i >= n {
		return 0, false
	}
	return i, true
}
