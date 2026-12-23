package roster

// The one form a config file's refusals and warnings take: the file and the
// line, then the key, what is there, what was expected, and the known key
// nearest a misspelt one.

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// unknownKey says key is none skein knows. table is the table it is in, as
// the file writes its header, or the kind of file whose top level it is, ""
// where that is no table of its own, and near the known
// key it likely meant, "" for none.
func unknownKey(key, table, near string) string {
	want := "a top-level key"
	if table != "" {
		want = "a key of " + table
	}
	msg := key + " is not a key skein knows (expected " + want + ")"
	if near != "" {
		msg += ". Did you mean " + near + "?"
	}
	return msg
}

// wrongKind says what is there, got, and what was expected, want, in the
// words that follow a key's name. oneOf are the values the key takes, none
// where it takes any of its kind.
func wrongKind(got, want string, oneOf ...string) string {
	msg := "is " + article(got) + " here, " + article(want) + " was expected"
	switch {
	case len(oneOf) > 0:
		return msg + " (one of " + strings.Join(oneOf, ", ") + ")"
	case want == spec.ValueBool.String():
		return msg + " (true or false)"
	}
	return msg
}

// article puts "a" or "an" before a kind's word, and nothing before the
// file's own text, which is quoted.
func article(word string) string {
	switch {
	case word == "" || word[0] == '"':
		return word
	case strings.ContainsRune("aeiou", rune(word[0])):
		return "an " + word
	}
	return "a " + word
}

// kindOf is the kind of raw, a value as TOML decodes it, in the words Bind
// gives a Doc's.
func kindOf(raw any) string {
	kind := spec.ValueDatetime // what is left: TOML's four dates and times
	switch raw.(type) {
	case string:
		kind = spec.ValueString
	case int64:
		kind = spec.ValueInt
	case float64:
		kind = spec.ValueFloat
	case bool:
		kind = spec.ValueBool
	case []any:
		kind = spec.ValueList
	case map[string]any:
		kind = spec.ValueTable
	case []map[string]any:
		kind = spec.ValueTables
	}
	return kind.String()
}

// tableOf is the table of doc that does not hold key, a path of a file read
// into v, as its header names it: [teams.core] for teams.core.laed, [[agent]]
// for an [[agent]] block's, and "" for a key of the top level.
func tableOf(doc spec.Doc, v any, key []string) string {
	i := 0
	for i < len(key) {
		if known := nearest.Keys(v, key[:i]); known != nil && !slices.Contains(known, key[i]) {
			break
		}
		i++
	}
	if i == 0 || i == len(key) {
		return ""
	}
	at := spec.Value{Table: &doc.Root}
	for _, k := range key[:i] {
		at, _ = at.Table.Get(k)
	}
	return header(strings.Join(key[:i], "."), at.Kind == spec.ValueTables)
}

// header is the header of the table called name: [[name]] where it is one of
// an array of tables.
func header(name string, array bool) string {
	if array {
		return "[[" + name + "]]"
	}
	return "[" + name + "]"
}

// atLines is errs, what a check of doc's values refused, each with the file
// and its key's line, in the file's order. A check's message begins with its
// key's path; one whose key the file does not hold has its table's line, and
// one of no key at all has the file alone.
func atLines(doc spec.Doc, errs ...error) error {
	lines := linesOf(doc)
	line := func(err error) int {
		word, _, _ := strings.Cut(err.Error(), " ")
		word = strings.ReplaceAll(strings.TrimSuffix(word, ":"), `"`, "")
		if table, ok := strings.CutPrefix(word, "["); ok {
			word = strings.TrimSuffix(table, "]")
		}
		return LineOf(lines, word)
	}
	slices.SortStableFunc(errs, func(a, b error) int {
		return cmp.Or(cmp.Compare(line(a), line(b)), strings.Compare(a.Error(), b.Error()))
	})
	out := make([]error, len(errs))
	for i, err := range errs {
		if n := line(err); n > 0 {
			out[i] = fmt.Errorf("%s:%d: %w", doc.Path, n, err)
		} else {
			out[i] = fmt.Errorf("%s: %w", doc.Path, err)
		}
	}
	return errors.Join(out...)
}
