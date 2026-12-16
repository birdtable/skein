package read

// File reads one config file into a spec.Doc: the size cap, go-toml's parse
// into a generic tree, and the lines of lines.go joined to each key.
// Three readers each had their own copy of this (formation, config's tree,
// machine.toml's); File is the one the roster move ends in, and read is the
// TOML home, so go-toml is imported here.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// MaxFile is the most of any one config file read: a person's file of a few
// dozen lines. It is config's cap, the number today.
const MaxFile = 1 << 20

// File reads the file at path as the config level level says it (machine,
// project, kind or agent) into a Doc.
//
// A file that is not there is Doc{Missing: true} and no error: whether that
// is a fault is the caller's, since a machine with no machine.toml is no
// fault. A file over MaxFile bytes is an error naming it, and a syntax error
// is an error that begins path:line, as formation's does.
//
// Each table's entries are in the order of their lines, a key sharing a line
// with another (an inline table's, a dotted key's) after it by name, since
// go-toml's generic tree keeps no order of its own. A list item takes its
// list's line, the walk telling no line of its own for an item. A list of
// tables written inline is a ValueTables as an [[array]] is: the generic
// tree does not tell them apart. A datetime is its text as go-toml prints
// it.
func File(path, level string) (spec.Doc, error) {
	doc := spec.Doc{Path: path, Level: level}
	src, err := readCapped(path)
	if errors.Is(err, fs.ErrNotExist) {
		doc.Missing = true
		return doc, nil
	}
	if err != nil {
		return doc, err
	}
	return parse(doc, src)
}

// Parse is src, a config file's bytes, read as File reads the file at path:
// a syntax error begins path:line. The bytes are the caller's, so a file
// skein carries, a starter kind's, reads as one on disk does.
func Parse(path, level string, src []byte) (spec.Doc, error) {
	return parse(spec.Doc{Path: path, Level: level}, src)
}

// parse is doc with src, the bytes of the file doc names, read into its Root.
func parse(doc spec.Doc, src []byte) (spec.Doc, error) {
	path := doc.Path
	tree, err := decode(path, src)
	if err != nil {
		return doc, err
	}
	b := builder{lines: tomllines.KeyLines(src)}
	root, err := b.table("", tree, 0)
	if err != nil {
		return doc, fmt.Errorf("%s: %w", path, err)
	}
	doc.Root = *root
	return doc, nil
}

// readCapped is the file's bytes, an error for more than MaxFile of them.
func readCapped(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // a config file the caller named
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // read only
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > MaxFile {
		return nil, fmt.Errorf("%s: %d bytes, more than the %d a config file may hold", path, st.Size(), MaxFile)
	}
	// the file may have grown since the stat: read one byte past the cap
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFile {
		return nil, fmt.Errorf("%s: more than the %d bytes a config file may hold", path, MaxFile)
	}
	return b, nil
}

// A builder turns go-toml's generic tree into a Doc's tables, with lines
// from the walk of the same source.
type builder struct {
	lines map[string]int
}

// at is the line of path, or of its nearest parent the walk names, and
// fallback where it names none.
func (b builder) at(path string, fallback int) int {
	if n := tomllines.LineOf(b.lines, path); n > 0 {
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
	t := &spec.Table{Line: line}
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
