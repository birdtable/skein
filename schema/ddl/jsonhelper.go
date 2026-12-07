package ddl

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/birdtable/skein/schema/record"
)

// The shared subset has no JSON function (12.3, ruling 69): SQLite reads a
// key as json_extract(col, '$.k'), PostgreSQL as (col::jsonb)->>'k' and
// DuckDB as json_extract_string(col, '$.k'). A view or a statement that
// needs a key of a JSON text column writes a helper in its text instead,
// and RenderJSON writes each one as the dialect reads it, so the text is
// the same for every dialect and the dialect is in this file alone. Nor
// does the subset read a time as a number the same way: SQLite and
// PostgreSQL hold a time as its milliseconds, DuckDB as a TIMESTAMPTZ. The
// set is closed at four:
//
//   - {json:col:key}, the key's value as text: a string as it is, a number
//     as its digits, an object or an array as its JSON. A boolean is
//     jsonbool's, since the two dialects write it differently as text.
//   - {jsonint:col:key}, the key's value as an integer, for a comparison or
//     a sum: an integer key, or a string of one.
//   - {jsonbool:col:key}, the key's boolean as 1 or 0, NULL for any other
//     value.
//   - {ms:col}, a time column as its Unix milliseconds, for arithmetic or a
//     comparison with a time held as an integer: the column itself in SQLite
//     and PostgreSQL, epoch_ms(col) in DuckDB. col may be named with its
//     table's alias, as c.at.
//
// A missing key, or a null, is NULL in every JSON helper and every dialect.
// col and key are names: a letter or _, then letters, digits and _. A key
// is one level of the object; a path is not in the set.

// helper is one {name:col:key} in a statement's text.
var helper = regexp.MustCompile(`^\{(?:(json|jsonint|jsonbool):([A-Za-z_][A-Za-z0-9_]*):([A-Za-z_][A-Za-z0-9_]*)|(ms):((?:[A-Za-z_][A-Za-z0-9_]*\.)?[A-Za-z_][A-Za-z0-9_]*))\}$`)

// RenderJSON is sql with each JSON helper written as d reads it. A brace
// that does not hold one of the three, or one left open, is an error,
// named with where it is; a brace in a string literal or a comment is
// left as it is.
//
// For DuckDB it also quotes each lower-case word that is both a name DuckDB
// reserves and a column of the record (at, end, offset): SQLite and
// PostgreSQL take those names bare, DuckDB only quoted. The shared subset
// writes its keywords in capitals, so no keyword is quoted.
func RenderJSON(d Dialect, sql string) (string, error) {
	write, err := jsonWriter(d)
	if err != nil {
		return "", err
	}
	var reserved map[string]bool
	if _, ok := d.(duckdb); ok {
		reserved = reservedColumns()
	}
	var b strings.Builder
	for i := 0; i < len(sql); i++ {
		if end := quoted(sql, i); end > i {
			b.WriteString(sql[i:end])
			i = end - 1
			continue
		}
		if reserved != nil && isWordStart(sql, i) {
			j := i
			for j < len(sql) && isWordByte(sql[j]) {
				j++
			}
			if w := sql[i:j]; reserved[w] {
				b.WriteString(`"` + w + `"`)
			} else {
				b.WriteString(w)
			}
			i = j - 1
			continue
		}
		if sql[i] != '{' {
			b.WriteByte(sql[i])
			continue
		}
		end := strings.IndexByte(sql[i:], '}')
		if end < 0 {
			return "", fmt.Errorf("a brace at byte %d is never closed: a helper is {json:col:key}, {jsonint:col:key}, {jsonbool:col:key} or {ms:col}", i)
		}
		m := helper.FindStringSubmatch(sql[i : i+end+1])
		if m == nil {
			return "", fmt.Errorf("%s at byte %d is no helper: the set is {json:col:key}, {jsonint:col:key}, {jsonbool:col:key} and {ms:col}", sql[i:i+end+1], i)
		}
		if m[4] != "" {
			b.WriteString(write(m[4], m[5], ""))
		} else {
			b.WriteString(write(m[1], m[2], m[3]))
		}
		i += end
	}
	return b.String(), nil
}

// quoted is the end of the string literal or the comment that starts at
// i in sql, i where none does. A literal left open runs to the end.
func quoted(sql string, i int) int {
	switch {
	case sql[i] == '\'':
		for j := i + 1; j < len(sql); j++ {
			if sql[j] == '\'' {
				if j+1 < len(sql) && sql[j+1] == '\'' {
					j++
					continue
				}
				return j + 1
			}
		}
		return len(sql)
	case strings.HasPrefix(sql[i:], "--"):
		if j := strings.IndexByte(sql[i:], '\n'); j >= 0 {
			return i + j
		}
		return len(sql)
	case strings.HasPrefix(sql[i:], "/*"):
		if j := strings.Index(sql[i+2:], "*/"); j >= 0 {
			return i + 2 + j + 2
		}
		return len(sql)
	}
	return i
}

// jsonWriter is how d writes a helper, given its name, column and key.
func jsonWriter(d Dialect) (func(name, col, key string) string, error) {
	switch d.(type) {
	case sqlite:
		return sqliteJSON, nil
	case postgres:
		return postgresJSON, nil
	case duckdb:
		return duckdbJSON, nil
	}
	return nil, fmt.Errorf("the dialect %T is not given the JSON helpers", d)
}

// sqliteJSON is a helper as SQLite reads it: json_extract, whose value is
// typed, cast to the helper's type; a boolean is told by json_type.
func sqliteJSON(name, col, key string) string {
	path := "'$." + key + "'"
	switch name {
	case "ms":
		return col
	case "jsonint":
		return "CAST(json_extract(" + col + ", " + path + ") AS INTEGER)"
	case "jsonbool":
		return "(CASE json_type(" + col + ", " + path + ") WHEN 'true' THEN 1 WHEN 'false' THEN 0 END)"
	}
	return "CAST(json_extract(" + col + ", " + path + ") AS TEXT)"
}

// postgresJSON is a helper as PostgreSQL reads it: the text column cast to
// jsonb, ->> for the key's text, -> for its JSON value.
func postgresJSON(name, col, key string) string {
	if name == "ms" {
		return col
	}
	doc := "(" + pgName(col) + "::jsonb)"
	switch name {
	case "jsonint":
		return "CAST(" + doc + "->>'" + key + "' AS BIGINT)"
	case "jsonbool":
		return "(CASE " + doc + "->'" + key + "' WHEN 'true'::jsonb THEN 1 WHEN 'false'::jsonb THEN 0 END)"
	}
	return "(" + doc + "->>'" + key + "')"
}

// duckdbJSON is a helper as DuckDB reads it: json_extract_string for a
// key's text, json_extract for its JSON value, and epoch_ms for a time's
// milliseconds. An integer that is not one is NULL, never an error.
func duckdbJSON(name, col, key string) string {
	if name == "ms" {
		if alias, c, ok := strings.Cut(col, "."); ok {
			return "epoch_ms(" + alias + "." + duckName(c) + ")"
		}
		return "epoch_ms(" + duckName(col) + ")"
	}
	path := "'$." + key + "'"
	col = duckName(col)
	switch name {
	case "jsonint":
		return "TRY_CAST(json_extract_string(" + col + ", " + path + ") AS BIGINT)"
	case "jsonbool":
		return "(CASE CAST(json_extract(" + col + ", " + path + ") AS VARCHAR) WHEN 'true' THEN 1 WHEN 'false' THEN 0 END)"
	}
	return "json_extract_string(" + col + ", " + path + ")"
}

// reservedColumns are the record's column names DuckDB reserves.
func reservedColumns() map[string]bool {
	out := map[string]bool{}
	for _, t := range record.Tables() {
		for _, c := range t.Columns {
			if duckReserved[c.Name] {
				out[c.Name] = true
			}
		}
	}
	return out
}

// isWordStart is whether a name starts at i in sql: a letter or _, not
// following a letter, a digit, _ or a quote.
func isWordStart(sql string, i int) bool {
	c := sql[i]
	letter := c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	return letter && (i == 0 || !isWordByte(sql[i-1]) && sql[i-1] != '"')
}

// isWordByte is whether c may be part of a name.
func isWordByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
