package record

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// The SQL subset (12.3, ruling 69) is what runs the same on SQLite and on
// PostgreSQL: a view or a statement keeps to it, so the schema's contract
// is the schema and not one dialect. The lint is a word list, not a parser.
// It reads a view's text and every statement (stm-lint), never a table's
// CHECK: a CHECK is DDL, which each dialect renders on its own (schema/ddl).
//
// In the subset, and used: window functions, CASE, COALESCE, ||, UNION ALL,
// ON CONFLICT DO UPDATE and DO NOTHING, RETURNING, IS NOT DISTINCT FROM, and
// named parameters as @name. Every *_at column is a time, which both
// dialects hold as integer milliseconds, so no date function is needed:
// days are divided out of the integer.

// A word is one thing outside the subset: what the error calls it, and
// the pattern that finds it, a keyword matched whole and in any case.
// shown, where set, is that the error also gives what was written, the
// pattern's first group; skip lets a match go that another word names.
type word struct {
	name  string
	re    *regexp.Regexp
	shown bool
	skip  func(sql string, end int) bool
}

func whole(pattern string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)\b(?:` + pattern + `)\b`)
}

func call(fn string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)\b` + fn + `\s*\(`)
}

// jsonbOp is PostgreSQL's jsonb operators, which SQLite does not have.
var jsonbOp = regexp.MustCompile(`@>|<@|#>>|#>|#-|\?\||\?&`)

// jsonFn and jsonArrow are a dialect's own reading of JSON: SQLite's json
// functions and both dialects' -> and ->>. A view reads a JSON key through
// a helper, {json:col:key}, {jsonint:col:key} or {jsonbool:col:key}, which
// schema/ddl writes per dialect (RenderJSON).
var (
	jsonFn    = regexp.MustCompile(`(?i)\b(jsonb?(?:_\w+)?)\s*\(`)
	jsonArrow = regexp.MustCompile(`(->>?)`)
)

// forbidden is the word list, in the order an error lists what it finds.
var forbidden = []word{
	{name: "GLOB", re: whole(`GLOB`)},
	{name: "strftime", re: whole(`strftime`)},
	{name: "date()", re: call(`date`)},
	{name: "datetime()", re: call(`datetime`)},
	{name: "typeof", re: whole(`typeof`)},
	{name: "pragma_", re: whole(`pragma(?:_\w*)?`)},
	{name: "INSERT OR", re: whole(`INSERT\s+OR`)},
	{name: "REPLACE INTO", re: whole(`REPLACE\s+INTO`)},
	{name: "rowid", re: whole(`rowid|_rowid_`)},
	{name: "AUTOINCREMENT", re: whole(`AUTOINCREMENT`)},
	{name: "ILIKE", re: whole(`ILIKE`)},
	{name: "the jsonb operator", re: jsonbOp, shown: true},
	{name: "the JSON function", re: jsonFn, shown: true},
	{name: "the JSON operator", re: jsonArrow, shown: true},
	{name: "the cast ::", re: regexp.MustCompile(`::`)},
	{name: param, re: regexp.MustCompile(`(\?\d*)`), shown: true,
		skip: func(sql string, end int) bool { return end < len(sql) && (sql[end] == '|' || sql[end] == '&') }},
	{name: param, re: regexp.MustCompile(`(?:^|[^:\w])(:[A-Za-z_]\w*)`), shown: true},
	{name: param, re: regexp.MustCompile(`(\$(?:\d+|[A-Za-z_]\w*))`), shown: true},
}

// param is how the error names a parameter written other than @name.
const param = "the parameter"

// Lint is what in sql is outside the subset, each word the list holds
// named with what (a view's or a statement's name), nil when nothing is.
// String literals and comments are not read: a word quoted as data is no
// use of it.
func Lint(what, sql string) error {
	code := blanked(sql)
	var errs []error
	for _, w := range forbidden {
		for _, m := range w.re.FindAllStringSubmatchIndex(code, -1) {
			if w.skip != nil && w.skip(code, m[1]) {
				continue
			}
			name := w.name
			if w.shown {
				from, to := m[0], m[1]
				if len(m) > 3 {
					from, to = m[2], m[3]
				}
				name += " " + code[from:to]
			}
			if w.name == param {
				name += " (the subset writes one as @name)"
			}
			if w.re == jsonFn || w.re == jsonArrow {
				name += " (a view reads a JSON key with {json:col:key}, {jsonint:col:key} or {jsonbool:col:key})"
			}
			errs = append(errs, fmt.Errorf("%s: %s is outside the SQL subset", what, name))
		}
	}
	return errors.Join(errs...)
}

// blanked is sql with its string literals and comments blanked to spaces,
// kept the same length, so a word inside one is not read as SQL.
func blanked(sql string) string {
	b := []byte(sql)
	for i := 0; i < len(b); i++ {
		switch {
		case b[i] == '\'':
			j := i + 1
			for ; j < len(b); j++ {
				if b[j] == '\'' {
					if j+1 < len(b) && b[j+1] == '\'' {
						j++
						continue
					}
					break
				}
			}
			blank(b, i+1, j)
			i = j
		case b[i] == '-' && i+1 < len(b) && b[i+1] == '-':
			j := i
			for j < len(b) && b[j] != '\n' {
				j++
			}
			blank(b, i, j)
			i = j
		case b[i] == '/' && i+1 < len(b) && b[i+1] == '*':
			j := strings.Index(string(b[i+2:]), "*/")
			end := len(b)
			if j >= 0 {
				end = i + 2 + j + 2
			}
			blank(b, i, end)
			i = end - 1
		}
	}
	return string(b)
}

func blank(b []byte, from, to int) {
	for k := from; k < to && k < len(b); k++ {
		if b[k] != '\n' {
			b[k] = ' '
		}
	}
}
