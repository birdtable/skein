package spec

import "testing"

// FuzzBind feeds Docs built from random bytes into Bind over formation's
// shape, nil maps and pointers included: whatever the Doc, Bind returns
// findings and never panics.
func FuzzBind(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{7, 2, 5, 7, 1, 6, 3, 1, 4})                   // agents.hub: a table of tables
	f.Add([]byte{7, 1, 7, 8, 1, 7, 2, 10, 1, 0, 3})            // teams as a table, an array of tables inside
	f.Add([]byte{7, 3, 0, 1, 2, 9, 3, 6, 1, 8, 2, 3, 4, 5, 9}) // mixed kinds, one out of range
	f.Add([]byte("09("))                                       // a table value with a nil *Table, for a map
	f.Add([]byte("0\x19"))                                     // an empty key at the top
	f.Fuzz(func(t *testing.T, data []byte) {
		g := &docGen{data: data}
		d := &Doc{Path: "/acme/skein.toml", Level: "project"}
		d.Root = *g.table(0)
		var r bindRoster
		found, err := Bind(d, &r)
		if err != nil {
			t.Fatalf("Bind error %v on a pointer to a struct", err)
		}
		for _, x := range found {
			if x.Path == "" || x.Want != "" && x.Got == "" {
				t.Fatalf("finding %+v has no path, or a kind wanted and none given", x)
			}
		}
	})
}

// docGen reads a Doc out of bytes: each byte picks the next choice, and
// the bytes running out ends every table and list.
type docGen struct {
	data []byte
	line int
}

// docKeys are bindRoster's keys and its tables' keys, a few cased
// otherwise and a few unknown, so random Docs reach every field.
func docKeys() []string {
	return []string{
		"version", "name", "cap", "share", "apply", "agents", "agent", "teams", "guards", "extra",
		"kind", "count", "tools", "idle", "lead", "members", "account_reserve", "floor",
		"hub", "core", "Version", "Untagged", "Skip", "hidden", "knd", "",
	}
}

func docStrings() []string {
	return []string{"", "acme", "90s", "5 min", "-1h", "9999999999h", "builder-2"}
}

func (g *docGen) next() int {
	if len(g.data) == 0 {
		return -1
	}
	b := int(g.data[0])
	g.data = g.data[1:]
	g.line++
	return b
}

func (g *docGen) table(depth int) *Table {
	t := &Table{Line: g.line}
	n := g.next()
	if n < 0 || depth > 4 {
		return t
	}
	for range n % 5 {
		k := g.next()
		if k < 0 {
			break
		}
		keys := docKeys()
		t.Set(keys[k%len(keys)], g.value(depth+1))
	}
	return t
}

func (g *docGen) value(depth int) Value {
	k := g.next()
	if k < 0 {
		return Value{}
	}
	v := Value{Line: g.line, Kind: ValueKind(k % 11)} // 9 and 10 are past the last kind
	arg := max(g.next(), 0)
	switch v.Kind {
	case ValueString, ValueDatetime:
		strs := docStrings()
		v.Str = strs[arg%len(strs)]
	case ValueInt:
		v.Int = int64(arg-128) << (arg % 56)
	case ValueFloat:
		v.Float = float64(arg-128) * 1e36
	case ValueBool:
		v.Bool = arg%2 == 1
	case ValueList:
		for range arg % 4 {
			if depth > 4 {
				break
			}
			v.List = append(v.List, g.value(depth+1))
		}
	case ValueTable:
		if arg%7 != 0 {
			v.Table = g.table(depth)
		}
	case ValueTables:
		for i := range arg % 4 {
			if depth > 4 {
				break
			}
			if i == 2 {
				v.Tables = append(v.Tables, nil)
				continue
			}
			v.Tables = append(v.Tables, g.table(depth))
		}
	case ValueAbsent:
	}
	return v
}
