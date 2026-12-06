package spec

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// A Finding is one value of a Doc that Bind could not put in its struct:
// a key the struct has no field for, or a value of the wrong kind. Path is
// the dotted path, a key that is not bare quoted as TOML writes it (the
// path Lookup takes where every key is bare), and Line the value's line. Want is the kind
// the field takes, "" for an unknown key, whose Nearest is the known key
// closest to it ("" for none close). Got is the kind the file gave.
type Finding struct {
	Path    string
	Line    int
	Want    string
	Got     string
	Nearest string
}

// String is the finding in the words formation's own check prints.
func (f Finding) String() string {
	if f.Want == "" {
		msg := f.Path + " is not a key skein knows"
		if f.Nearest != "" {
			msg += ". Did you mean " + f.Nearest + "?"
		}
		return msg
	}
	return f.Path + ": " + article(f.Got) + " given for " + article(f.Want)
}

// article puts "a" or "an" before a kind's word, and nothing before the
// file's own text, which Got quotes.
func article(word string) string {
	switch {
	case word == "" || word[0] == '"':
		return word
	case strings.ContainsRune("aeiou", rune(word[0])):
		return "an " + word
	}
	return "a " + word
}

// ErrBindTarget is Bind's answer for a target that is not a pointer to a
// struct: the caller's mistake, never the file's.
var ErrBindTarget = errors.New("spec: Bind wants a non-nil pointer to a struct")

// Bind fills the struct v points to from d, by the fields' toml tags as
// go-toml/v2 reads them: a key matches its field's name exactly, else
// without regard to case. It takes strings, booleans, integers (held to
// the field's range), floats (an integer too), a time.Duration from a
// string time.ParseDuration reads, slices from lists and arrays of
// tables, maps of string keys from tables, nested structs, pointers to
// any of these, and an interface field as the plain Go value.
//
// Every value it cannot place is a Finding, in file order, and the rest
// are still set: a field the file does not name keeps what v held, so
// defaults set before Bind stay. A missing Doc sets nothing.
func Bind(d *Doc, v any) ([]Finding, error) {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct {
		return nil, ErrBindTarget
	}
	if d == nil || d.Missing {
		return nil, nil
	}
	var b binder
	b.table("", &d.Root, rv.Elem())
	return b.found, nil
}

type binder struct {
	found []Finding
}

func (b *binder) wrong(path string, v Value, t reflect.Type) {
	b.found = append(b.found, Finding{Path: path, Line: v.Line, Want: want(t), Got: v.Kind.String()})
}

// join adds key to a finding's path as TOML writes it: a key that is not
// bare (empty, or with a dot or a space in it) quoted, so the path is
// never empty and a dot in it always parts two keys.
func join(path, key string) string {
	if !bareKey(key) {
		key = strconv.Quote(key)
	}
	if path == "" {
		return key
	}
	return path + "." + key
}

// bareKey says whether key is a TOML bare key: letters, digits, _ and -.
func bareKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func isDuration(t reflect.Type) bool { return t == reflect.TypeFor[time.Duration]() }

// value puts v into dst, which is settable.
func (b *binder) value(path string, v Value, dst reflect.Value) {
	t := dst.Type()
	if isDuration(t) {
		b.duration(path, v, dst)
		return
	}
	switch t.Kind() {
	case reflect.Pointer:
		elem := reflect.New(t.Elem())
		if !dst.IsNil() {
			elem.Elem().Set(dst.Elem())
		}
		n := len(b.found)
		b.value(path, v, elem.Elem())
		// A pointer stays nil when its value itself was wrong; a finding
		// deeper in a table it holds leaves the rest of that table set.
		if len(b.found) == n || b.found[n].Path != path || !dst.IsNil() {
			dst.Set(elem)
		}
	case reflect.Interface:
		if raw := plain(v); raw != nil && reflect.TypeOf(raw).AssignableTo(t) {
			dst.Set(reflect.ValueOf(raw))
			return
		}
		b.wrong(path, v, t)
	case reflect.String:
		if v.Kind != ValueString {
			b.wrong(path, v, t)
			return
		}
		dst.SetString(v.Str)
	case reflect.Bool:
		if v.Kind != ValueBool {
			b.wrong(path, v, t)
			return
		}
		dst.SetBool(v.Bool)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		b.integer(path, v, dst)
	case reflect.Float32, reflect.Float64:
		b.float(path, v, dst)
	case reflect.Slice:
		b.slice(path, v, dst)
	case reflect.Map:
		b.mapOf(path, v, dst)
	case reflect.Struct:
		if v.Kind != ValueTable {
			b.wrong(path, v, t)
			return
		}
		b.table(path, v.Table, dst)
	default:
		b.wrong(path, v, t)
	}
}

func (b *binder) duration(path string, v Value, dst reflect.Value) {
	if v.Kind != ValueString {
		b.wrong(path, v, dst.Type())
		return
	}
	d, err := time.ParseDuration(v.Str)
	if err != nil {
		b.found = append(b.found, Finding{Path: path, Line: v.Line, Want: want(dst.Type()), Got: strconv.Quote(v.Str)})
		return
	}
	dst.SetInt(int64(d))
}

// integer sets an integer field, held to its range: a value outside it is
// a finding that names the range and the value.
func (b *binder) integer(path string, v Value, dst reflect.Value) {
	if v.Kind != ValueInt {
		b.wrong(path, v, dst.Type())
		return
	}
	lo, hi := int64(0), int64(math.MaxInt64)
	if dst.CanInt() {
		lo, hi = -1<<(dst.Type().Bits()-1), 1<<(dst.Type().Bits()-1)-1
	} else if dst.Type().Bits() < 64 {
		hi = 1<<dst.Type().Bits() - 1
	}
	if v.Int < lo || v.Int > hi {
		b.found = append(b.found, Finding{Path: path, Line: v.Line,
			Want: fmt.Sprintf("%s from %d to %d", ValueInt, lo, hi), Got: fmt.Sprintf("%s %d", ValueInt, v.Int)})
		return
	}
	dst.Set(reflect.ValueOf(v.Int).Convert(dst.Type())) // in range, so nothing is cut
}

func (b *binder) float(path string, v Value, dst reflect.Value) {
	var f float64
	switch v.Kind {
	case ValueFloat:
		f = v.Float
	case ValueInt:
		f = float64(v.Int)
	default:
		b.wrong(path, v, dst.Type())
		return
	}
	if dst.Kind() == reflect.Float32 && !math.IsInf(f, 0) && !math.IsNaN(f) && math.Abs(f) > math.MaxFloat32 {
		b.wrong(path, v, dst.Type())
		return
	}
	dst.SetFloat(f)
}

// slice replaces dst whole, as a decoder does: from a list, item by item,
// or from an array of tables, table by table.
func (b *binder) slice(path string, v Value, dst reflect.Value) {
	var items []Value
	switch v.Kind {
	case ValueList:
		items = v.List
	case ValueTables:
		items = make([]Value, len(v.Tables))
		for i, t := range v.Tables {
			items[i] = Value{Kind: ValueTable, Line: v.Line, Table: t}
			if t != nil {
				items[i].Line = t.Line
			}
		}
	default:
		b.wrong(path, v, dst.Type())
		return
	}
	out := reflect.MakeSlice(dst.Type(), len(items), len(items))
	for i, item := range items {
		b.value(join(path, strconv.Itoa(i)), item, out.Index(i))
	}
	dst.Set(out)
}

// mapOf adds a table's keys to dst, made when nil: each key is a name the
// file chooses, so none is unknown.
func (b *binder) mapOf(path string, v Value, dst reflect.Value) {
	t := dst.Type()
	if v.Kind != ValueTable || t.Key().Kind() != reflect.String {
		b.wrong(path, v, t)
		return
	}
	if dst.IsNil() {
		dst.Set(reflect.MakeMap(t))
	}
	if v.Table == nil { // a reader's empty table, read as one with no keys
		return
	}
	for _, e := range v.Table.Entries {
		elem := reflect.New(t.Elem()).Elem()
		b.value(join(path, e.Key), e.Value, elem)
		dst.SetMapIndex(reflect.ValueOf(e.Key).Convert(t.Key()), elem)
	}
}

// table fills the struct dst from tbl's keys, each by its field.
func (b *binder) table(path string, tbl *Table, dst reflect.Value) {
	if tbl == nil {
		return
	}
	t := dst.Type()
	var known []string
	fields := map[string]int{}
	for i := range t.NumField() {
		if name, ok := tomlName(t.Field(i)); ok {
			known = append(known, name)
			fields[name] = i
		}
	}
	for _, e := range tbl.Entries {
		i, ok := fields[e.Key]
		if !ok {
			i, ok = fold(e.Key, known, fields)
		}
		if !ok {
			b.found = append(b.found, Finding{Path: join(path, e.Key), Line: e.Value.Line, Nearest: nearest.Name(e.Key, known)})
			continue
		}
		b.value(join(path, e.Key), e.Value, dst.Field(i))
	}
}

// fold is go-toml/v2's second try: the first field whose name matches key
// without regard to case.
func fold(key string, known []string, fields map[string]int) (int, bool) {
	for _, name := range known {
		if strings.EqualFold(name, key) {
			return fields[name], true
		}
	}
	return 0, false
}

// tomlName is the key a field decodes, as kernel/nearest reads the tag:
// false for an unexported or skipped field. The two must agree, so that
// the nearest key a finding names is one Bind would take.
func tomlName(f reflect.StructField) (string, bool) {
	if !f.IsExported() {
		return "", false
	}
	tag, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
	switch tag {
	case "-":
		return "", false
	case "":
		return f.Name, true
	}
	return tag, true
}

// plain is v as an interface field holds it: string, int64, float64,
// bool, []any or map[string]any; nil for an absent value or a nil table.
func plain(v Value) any {
	switch v.Kind {
	case ValueString, ValueDatetime:
		return v.Str
	case ValueInt:
		return v.Int
	case ValueFloat:
		return v.Float
	case ValueBool:
		return v.Bool
	case ValueList:
		out := make([]any, len(v.List))
		for i, item := range v.List {
			out[i] = plain(item)
		}
		return out
	case ValueTable:
		return plainTable(v.Table)
	case ValueTables:
		out := make([]any, len(v.Tables))
		for i, t := range v.Tables {
			out[i] = plainTable(t)
		}
		return out
	case ValueAbsent:
	}
	return nil
}

func plainTable(t *Table) any {
	if t == nil {
		return nil
	}
	out := make(map[string]any, len(t.Entries))
	for _, e := range t.Entries {
		out[e.Key] = plain(e.Value)
	}
	return out
}

// want is the kind a field of type t takes, in ValueKind's words.
func want(t reflect.Type) string {
	if isDuration(t) {
		return "duration"
	}
	switch t.Kind() {
	case reflect.Pointer:
		return want(t.Elem())
	case reflect.String:
		return ValueString.String()
	case reflect.Bool:
		return ValueBool.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return ValueInt.String()
	case reflect.Float32, reflect.Float64:
		return ValueFloat.String()
	case reflect.Slice:
		e := t.Elem()
		for e.Kind() == reflect.Pointer {
			e = e.Elem()
		}
		if e.Kind() == reflect.Struct || e.Kind() == reflect.Map {
			return ValueTables.String()
		}
		return ValueList.String()
	case reflect.Map, reflect.Struct:
		return ValueTable.String()
	case reflect.Interface:
		return "value"
	default:
		return t.String()
	}
}
