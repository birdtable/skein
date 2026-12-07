// Package nearest is skein's one "Did you mean": the known
// word closest to a typo, and the keys a TOML table can hold, read from the
// struct its file decodes into. The distance is go-edlib's optimal string
// alignment, where a swap of two neighbours is one edit ("laed" is one from
// "lead"); what is skein's is the pick and the threshold.
package nearest

import (
	"reflect"
	"slices"
	"strings"

	"github.com/hbollon/go-edlib"
)

// Name is the known name closest to got, "" when none is close: one edit
// for a short word, two for a longer one, or a prefix.
func Name(got string, known []string) string {
	best, bestD := "", 3
	for _, k := range known {
		d := edlib.OSADamerauLevenshteinDistance(got, k)
		if len(got) >= 3 && strings.HasPrefix(k, got) {
			d = min(d, 1)
		}
		if d < bestD || (d == bestD && k < best) {
			best, bestD = k, d
		}
	}
	if bestD > 2 || (bestD == 2 && len(got) < 5) {
		return ""
	}
	return best
}

// Key is the known key nearest the first part of path that its table does
// not hold, in a file decoded into v, "" when none is near: max_age for
// phase.max_agee, and teams for teamz.web, where the misspelt table is the
// part that leaves the file's keys and every part after it is unknown with
// it. A map's free names are never the misspelt part.
func Key(v any, path []string) string {
	for i := range path {
		known := Keys(v, path[:i])
		if known == nil {
			continue
		}
		if !slices.Contains(known, path[i]) {
			return Name(path[i], known)
		}
	}
	return ""
}

// Keys are the keys the table at path may hold in a file decoded into v,
// read from its toml tags, sorted; nil where the path is not a table of
// fixed keys (a map of free names, or a value). A map's key is a name the
// file chooses, so a path steps over it: teams.<any>.lead.
func Keys(v any, path []string) []string {
	t := reflect.TypeOf(v)
	for _, step := range path {
		t = table(t)
		switch {
		case t == nil:
			return nil
		case t.Kind() == reflect.Map:
			t = t.Elem()
		default:
			f, ok := field(t, step)
			if !ok {
				return nil
			}
			t = f
		}
	}
	t = table(t)
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	var out []string
	for i := range t.NumField() {
		if name, ok := tomlName(t.Field(i)); ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// table is t with pointers and slices taken off, as an array of tables
// reads: nil for an interface, which holds anything.
func table(t reflect.Type) reflect.Type {
	for t != nil && (t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice) {
		t = t.Elem()
	}
	if t != nil && t.Kind() == reflect.Interface {
		return nil
	}
	return t
}

func field(t reflect.Type, key string) (reflect.Type, bool) {
	for i := range t.NumField() {
		if name, ok := tomlName(t.Field(i)); ok && name == key {
			return t.Field(i).Type, true
		}
	}
	return nil, false
}

// tomlName is the key a field decodes, as go-toml/v2 reads the tag;
// false for an unexported or skipped field.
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
