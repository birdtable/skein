package tomllines

// A config file's bytes as a spec.Doc: go-toml's parse into a generic tree,
// and the walk's lines joined to each key. It sits beside the walk so a
// domain package's caller and facts/roster/read read a file the same way.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Doc is src, the bytes of the config file at path, as a Doc of level: a
// syntax error is an error that begins path:line.
//
// Each table's entries are in the order of their lines, a key sharing a line
// with another (an inline table's, a dotted key's) after it by name, since
// go-toml's generic tree keeps no order of its own. A list item takes its
// list's line, the walk telling no line of its own for an item. A list of
// tables written inline is a ValueTables as an [[array]] is: the generic
// tree does not tell them apart. A datetime is its text as go-toml prints
// it.
func Doc(path, level string, src []byte) (spec.Doc, error) {
	doc := spec.Doc{Path: path, Level: level}
	tree, err := Tree(path, src)
	if err != nil {
		return doc, err
	}
	b := builder{lines: LinesOf(src)}
	root, err := b.table("", tree, 0)
	if err != nil {
		return doc, fmt.Errorf("%s: %w", path, err)
	}
	doc.Root = *root
	return doc, nil
}

// Tree is src's generic tree, every table a map and every array a slice, and
// a syntax error as show:line.
func Tree(show string, src []byte) (map[string]any, error) {
	var t map[string]any
	if err := toml.Unmarshal(src, &t); err != nil {
		if de, ok := errors.AsType[*toml.DecodeError](err); ok {
			row, _ := de.Position()
			return nil, fmt.Errorf("%s:%d: %s", show, row, Said(de))
		}
		return nil, fmt.Errorf("%s: %w", show, err)
	}
	return t, nil
}

// Said is what de says is wrong, without the library's name, and of a key
// the file sets twice also what was expected.
func Said(de *toml.DecodeError) string {
	msg := strings.TrimPrefix(de.Error(), "toml: ")
	if strings.HasPrefix(msg, "key ") && strings.HasSuffix(msg, " is already defined") {
		msg += ", and a key is set once"
	}
	return msg
}

// A builder turns go-toml's generic tree into a Doc's tables, with lines
// from the walk of the same source.
type builder struct {
	lines Lines
}

// at is the line of path, or of its nearest parent the walk names, and
// fallback where it names none.
func (b builder) at(path string, fallback int) int {
	if n := LineOf(b.lines.Keys, path); n > 0 {
		return n
	}
	return fallback
}

// table is the Table of m, the table at path, whose own line is line.
func (b builder) table(path string, m map[string]any, line int) (*spec.Table, error) {
	type keyed struct {
		key  string
		line int
	}
	keys := make([]keyed, 0, len(m))
	for k := range m {
		keys = append(keys, keyed{k, b.at(join(path, k), line)})
	}
	slices.SortFunc(keys, func(x, y keyed) int {
		if x.line != y.line {
			return x.line - y.line
		}
		return strings.Compare(x.key, y.key)
	})
	_, header := b.lines.Headers[path]
	_, whole := b.lines.set[path]
	t := &spec.Table{Line: line, Header: header, Inline: whole && !header}
	for _, k := range keys {
		v, err := b.value(join(path, k.key), m[k.key], k.line)
		if err != nil {
			return nil, err
		}
		t.Entries = append(t.Entries, spec.Entry{Key: k.key, Value: v})
	}
	return t, nil
}

// value is v, what the file holds at path on line, as a Value.
func (b builder) value(path string, v any, line int) (spec.Value, error) {
	switch x := v.(type) {
	case string:
		return spec.Value{Kind: spec.ValueString, Line: line, Str: x}, nil
	case int64:
		return spec.Value{Kind: spec.ValueInt, Line: line, Int: x}, nil
	case float64:
		return spec.Value{Kind: spec.ValueFloat, Line: line, Float: x}, nil
	case bool:
		return spec.Value{Kind: spec.ValueBool, Line: line, Bool: x}, nil
	case time.Time:
		return spec.Value{Kind: spec.ValueDatetime, Line: line, Str: x.Format(time.RFC3339Nano)}, nil
	case toml.LocalDate:
		return spec.Value{Kind: spec.ValueDatetime, Line: line, Str: x.String()}, nil
	case toml.LocalTime:
		return spec.Value{Kind: spec.ValueDatetime, Line: line, Str: x.String()}, nil
	case toml.LocalDateTime:
		return spec.Value{Kind: spec.ValueDatetime, Line: line, Str: x.String()}, nil
	case map[string]any:
		t, err := b.table(path, x, line)
		if err != nil {
			return spec.Value{}, err
		}
		return spec.Value{Kind: spec.ValueTable, Line: line, Table: t}, nil
	case []any:
		return b.list(path, x, line)
	}
	return spec.Value{}, fmt.Errorf("%s: a %T, which no value kind holds", path, v)
}

// list is xs, the list at path, a ValueTables where it is only tables.
func (b builder) list(path string, xs []any, line int) (spec.Value, error) {
	if tables := allTables(xs); tables != nil {
		out := spec.Value{Kind: spec.ValueTables, Line: line}
		for i, m := range tables {
			t, err := b.table(fmt.Sprintf("%s[%d]", path, i), m, b.at(fmt.Sprintf("%s[%d]", path, i), line))
			if err != nil {
				return spec.Value{}, err
			}
			out.Tables = append(out.Tables, t)
		}
		return out, nil
	}
	out := spec.Value{Kind: spec.ValueList, Line: line}
	for i, x := range xs {
		v, err := b.value(fmt.Sprintf("%s[%d]", path, i), x, line)
		if err != nil {
			return spec.Value{}, err
		}
		out.List = append(out.List, v)
	}
	return out, nil
}

// allTables is xs as tables, nil unless xs holds at least one and every item
// is a table.
func allTables(xs []any) []map[string]any {
	if len(xs) == 0 {
		return nil
	}
	out := make([]map[string]any, len(xs))
	for i, x := range xs {
		m, ok := x.(map[string]any)
		if !ok {
			return nil
		}
		out[i] = m
	}
	return out
}
