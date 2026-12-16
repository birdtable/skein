package tomllines

// The key-line reader: where a TOML file's keys are, from one walk of
// go-toml's parser, since the decoder keeps no positions. It is
// formation's walk, which formation keeps as its own until it stops reading
// TOML: domain may not import facts, nor facts domain. It is a leaf so the
// machine file's adapter can hand it to config through spec.ConfigFiles.

import (
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2/unstable"
)

// Lines is where a TOML file's keys are, from one walk of go-toml's parser:
// Keys, each key's dotted path to the line (from 1) that sets it; Headers,
// the tables a [header] or [[header]] opens, to its line; and Tables, the
// lines of keys each top-level table holds.
//
// A path is the keys joined with dots, as a person writes them: an [[x]]
// block's keys are x[0].k, x[1].k, in the file's order; every table a header
// or a dotted key opens has the line it is first opened on; a key inside an
// inline table has its own line. go-toml's parser package is unstable:
// lines_test.go holds this walk, and formation's keylines_test.go its own.
type Lines struct {
	Keys, Headers, Tables map[string]int
	// set are the paths a header or a key=value names whole, without the
	// tables a dotted key or a header only opens on the way, or the keys
	// inside an inline table: the lines this package's readers have told
	// since before the walk was theirs (keyLines).
	set map[string]int
}

// KeyLines maps each key's dotted path in src to the line that sets it, as
// Lines says. A file the parser refuses gives the lines read before the
// fault: the decoder says where the fault is.
func KeyLines(src []byte) map[string]int { return LinesOf(src).Keys }

// TableLines counts src's lines of keys by the top-level table they sit in:
// "defaults" for [defaults] and a dotted defaults.x, "agent" for every
// [[agent]] block, "" for nothing, since a bare key above the first table is
// counted under its own first part. A header is a line, and a value over
// several lines counts each line that is not blank or a comment.
func TableLines(src []byte) map[string]int { return LinesOf(src).Tables }

// LineOf is the line of path in lines, or of the nearest parent it names, 0
// when none.
func LineOf(lines map[string]int, path string) int {
	for {
		if n, ok := lines[path]; ok {
			return n
		}
		i := strings.LastIndexAny(path, ".[")
		if i < 0 {
			return 0
		}
		path = path[:i]
	}
}

// Named are the lines as the roster's readers tell them: each path a
// header or a key=value names whole, and no other. A table a dotted key only
// opens, and a key inside an inline table, take the line of the nearest path
// named whole through LineOf, so a key over several lines of an inline table
// is told at the line its outer key starts on.
func (l Lines) Named() map[string]int { return l.set }

// LinesOf is src's Lines.
func LinesOf(src []byte) Lines {
	out := Lines{Keys: map[string]int{}, Headers: map[string]int{}, Tables: map[string]int{}, set: map[string]int{}}
	text := strings.Split(string(src), "\n")
	var p unstable.Parser
	p.Reset(src)
	table, top := "", ""
	arrays := map[string]int{}
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			parts := keyOf(&p, e)
			n := parts[0].line
			name := partNames(parts)
			out.opens(parts, "")
			if e.Kind == unstable.ArrayTable {
				i := arrays[name]
				arrays[name] = i + 1
				name += "[" + strconv.Itoa(i) + "]"
				setOnce(out.Keys, name, n)
			}
			setOnce(out.set, name, n)
			if _, ok := out.Headers[name]; !ok {
				out.Headers[name] = n
			}
			table, top = name, parts[0].name
			out.Tables[top]++
		case unstable.KeyValue:
			parts := keyOf(&p, e)
			out.opens(parts, table)
			path := join(table, partNames(parts))
			setOnce(out.set, path, parts[0].line)
			out.inline(&p, e.Value(), path)
			at := top
			if at == "" {
				at = parts[0].name
			}
			sh := p.Shape(e.Raw)
			out.Tables[at] += setLines(text, sh.Start.Line, sh.End.Line)
		default: // a comment or a value: no table and no key of its own
		}
	}
	return out
}

// setLines is how many of text's lines from to through (1-based) set
// something: neither blank nor a comment.
func setLines(text []string, from, through int) int {
	n := 0
	for l := from; l <= through && l <= len(text); l++ {
		if t := strings.TrimSpace(text[l-1]); t != "" && t[0] != '#' {
			n++
		}
	}
	return n
}

// A keyPart is one part of a dotted key and the line it starts on.
type keyPart struct {
	name string
	line int
}

// KeyOf is the parts of e's key, an expression p is at. A key has at least
// one.
func keyOf(p *unstable.Parser, e *unstable.Node) []keyPart {
	var parts []keyPart
	it := e.Key()
	for it.Next() {
		k := it.Node()
		at := p.Shape(k.Raw).Start
		parts = append(parts, keyPart{string(k.Data), at.Line})
	}
	return parts
}

// PartNames is parts' names joined with dots.
func partNames(parts []keyPart) string {
	s := make([]string, len(parts))
	for i, k := range parts {
		s[i] = k.name
	}
	return strings.Join(s, ".")
}

// opens sets the line of under's key parts, the first part's, and of each
// table they open.
func (l Lines) opens(parts []keyPart, under string) {
	for i := range parts {
		setOnce(l.Keys, join(under, partNames(parts[:i+1])), parts[0].line)
	}
}

// inline sets the lines of the keys of v, an inline table at path, and of
// the inline tables inside it.
func (l Lines) inline(p *unstable.Parser, v *unstable.Node, path string) {
	if v.Kind != unstable.InlineTable {
		return
	}
	it := v.Children()
	for it.Next() {
		kv := it.Node()
		if kv.Kind != unstable.KeyValue {
			continue
		}
		parts := keyOf(p, kv)
		l.opens(parts, path)
		l.inline(p, kv.Value(), join(path, partNames(parts)))
	}
}

func setOnce(m map[string]int, k string, n int) {
	if _, ok := m[k]; !ok {
		m[k] = n
	}
}

func join(table, key string) string {
	if table == "" {
		return key
	}
	return table + "." + key
}

// Reader is the walk as a spec.KeyLines.
type Reader struct{}

// KeyLines is KeyLines.
func (Reader) KeyLines(src []byte) map[string]int { return KeyLines(src) }

// TableLines is TableLines.
func (Reader) TableLines(src []byte) map[string]int { return TableLines(src) }
