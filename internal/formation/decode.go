package formation

// The roster's file as go-toml reads it: domainroster.Decoder, the one place the
// roster's TOML is decoded and its lines read, and the files beside it
// read, so domain/roster names no TOML library and reads nothing itself.

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	domainroster "github.com/birdtable/skein/internal/domain/roster" // a test of this package names a const roster
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Parse reads and checks a formation held in memory. path is only for the
// errors, and the folder its kinds/ and agents/ files are read from.
func Parse(path string, b []byte) (*Formation, error) { return domainroster.Read(path, b, decoder{}) }

// decoder is domainroster.Decoder on go-toml and the wired config files.
type decoder struct{}

var _ domainroster.Decoder = decoder{}

func (decoder) Lines(src []byte) domainroster.Lines {
	l := readLines(src)
	return domainroster.Lines{Keys: l.keys, Headers: l.headers, Tables: l.tables}
}

func (decoder) Strict(src []byte, v any) ([]domainroster.Missing, error) {
	err := toml.NewDecoder(bytes.NewReader(src)).DisallowUnknownFields().Decode(v)
	missing, ok := errors.AsType[*toml.StrictMissingError](err)
	if !ok {
		return nil, fault(err)
	}
	l := readLines(src)
	out := make([]domainroster.Missing, 0, len(missing.Errors))
	for _, e := range missing.Errors {
		row, _ := e.Position()
		out = append(out, domainroster.Missing{Key: l.keyAt(&e), Line: row})
	}
	return out, nil
}

func (decoder) Lax(src []byte, v any) error {
	return fault(toml.NewDecoder(bytes.NewReader(src)).Decode(v))
}

// fault is err as a *domainroster.Fault where go-toml says where it is.
func fault(err error) error {
	de, ok := errors.AsType[*toml.DecodeError](err)
	if !ok {
		return err
	}
	row, _ := de.Position()
	msg := goField.ReplaceAllString(strings.TrimPrefix(de.Error(), "toml: "), "into a value ")
	return &domainroster.Fault{Line: row, Key: de.Key(), Msg: msg}
}

// goField is the Go struct field go-toml names where a value has the wrong
// type ("into struct field formation.Formation.Cap of type int"): the code's
// name, not the file's, so a person reads the key and the type alone.
var goField = regexp.MustCompile(`into struct field \S+ `)

// Keys is the keys of the TOML file at path, none where it can't be read.
func (decoder) Keys(path string) map[string]any {
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return nil // no reader wired reads nothing, as an unreadable file; config.Load refuses it
	}
	b, err := files.Read(path, maxFile)
	if err != nil {
		return nil
	}
	m := map[string]any{}
	if toml.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// List is the names of the files in dir, none where it can't be read.
func (decoder) List(dir string) []string {
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return nil // no reader wired reads nothing, as an unreadable folder; config.Load refuses it
	}
	names, err := files.List(dir)
	if err != nil {
		return nil
	}
	return names
}

// fileLines is where a TOML file's keys are, from one walk of go-toml's
// parser: keys, each key's dotted path to the line (from 1) that sets it;
// headers, the tables a [header] or [[header]] opens, to its line; and
// tables, the lines of keys each top-level table holds (domainroster.Lines).
//
// A path is the keys joined with dots, as a person writes them: an [[x]]
// block's keys are x[0].k, x[1].k, in the file's order; every table a header
// or a dotted key opens has the line it is first opened on; a key inside an
// inline table has its own line. go-toml's parser package is unstable, and
// this walk is the one place skein reads it: keylines_test.go holds it.
type fileLines struct {
	keys, headers, tables map[string]int
	// at is the path of the key at each line and column, where go-toml's
	// errors point.
	at map[[2]int]string
}

// KeyLines maps each key's dotted path in src to the line that sets it, as
// fileLines says. A file the parser refuses gives the lines read before the
// fault: the decoder says where the fault is.
func KeyLines(src []byte) map[string]int { return readLines(src).keys }

// TableLines counts src's lines of keys by the top-level table they sit in:
// "defaults" for [defaults] and a dotted defaults.x, "agent" for every
// [[agent]] block, "" for nothing, since a bare key above the first table is
// counted under its own first part. A header is a line, and a value over
// several lines counts each line that is not blank or a comment.
func TableLines(src []byte) map[string]int { return readLines(src).tables }

func readLines(src []byte) fileLines {
	out := fileLines{keys: map[string]int{}, headers: map[string]int{}, tables: map[string]int{}, at: map[[2]int]string{}}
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
				out.set(name, n)
			}
			if _, ok := out.headers[name]; !ok {
				out.headers[name] = n
			}
			table, top = name, parts[0].name
			out.tables[top]++
		case unstable.KeyValue:
			parts := keyOf(&p, e)
			out.opens(parts, table)
			out.inline(&p, e.Value(), join(table, partNames(parts)))
			at := top
			if at == "" {
				at = parts[0].name
			}
			sh := p.Shape(e.Raw)
			out.tables[at] += setLines(text, sh.Start.Line, sh.End.Line)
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

// A keyPart is one part of a dotted key and where it starts.
type keyPart struct {
	name      string
	line, col int
}

// keyOf is the parts of e's key. A key has at least one.
func keyOf(p *unstable.Parser, e *unstable.Node) []keyPart {
	var parts []keyPart
	it := e.Key()
	for it.Next() {
		k := it.Node()
		at := p.Shape(k.Raw).Start
		parts = append(parts, keyPart{string(k.Data), at.Line, at.Column})
	}
	return parts
}

func partNames(parts []keyPart) string {
	s := make([]string, len(parts))
	for i, k := range parts {
		s[i] = k.name
	}
	return strings.Join(s, ".")
}

func join(table, key string) string {
	if table == "" {
		return key
	}
	return table + "." + key
}

// keyAt is the whole path of the key e points at, without an [[x]] block's
// index: go-toml's own leaves out an inline table's key (agents.moddel for
// agents.hub.moddel), so the walk's is taken where the two end in one key.
func (l fileLines) keyAt(e *toml.DecodeError) []string {
	k := e.Key()
	row, col := e.Position()
	path, ok := l.at[[2]int{row, col}]
	if !ok {
		return k
	}
	parts := strings.Split(arrayIndex.ReplaceAllString(path, ""), ".")
	if len(k) > 0 && parts[len(parts)-1] != k[len(k)-1] {
		return k
	}
	return parts
}

// arrayIndex is an [[x]] block's index in a path, x[0].
var arrayIndex = regexp.MustCompile(`\[\d+\]`)

// opens sets the line of under's key parts, the first part's, and of each
// table they open, and where each part is.
func (l fileLines) opens(parts []keyPart, under string) {
	for i, k := range parts {
		path := join(under, partNames(parts[:i+1]))
		l.set(path, parts[0].line)
		l.at[[2]int{k.line, k.col}] = path
	}
}

// inline sets the lines of the keys of v, an inline table at path, and of
// the inline tables inside it.
func (l fileLines) inline(p *unstable.Parser, v *unstable.Node, path string) {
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

func (l fileLines) set(path string, n int) {
	if _, ok := l.keys[path]; !ok {
		l.keys[path] = n
	}
}
