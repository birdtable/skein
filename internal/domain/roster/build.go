package roster

// The roster made from skein.toml as a Doc: its values bound to a Formation,
// a key skein does not know and a value of the wrong kind told by line, then
// the checks. Nothing here reads a file or names a TOML library.

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/birdtable/skein/internal/kernel/retired"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Beside is the files beside the roster, read by Build's caller.
type Beside interface {
	// File is the TOML file at path, a Doc with no keys where it can't be
	// read: config says what is wrong with it.
	File(path string) spec.Doc
	// List is the names of the files in dir, none where it can't be read.
	List(dir string) []string
}

// Build makes the roster doc holds and checks it. src is the file's bytes,
// which Source and Version give; doc.Path names the file in an error and
// the folder beside reads from.
//
// A key 0.6 renamed is read as its new one for one release, and Unknown says so.
func Build(doc spec.Doc, src []byte, beside Beside) (*Formation, error) {
	doc, old := renamed(doc)
	f := &Formation{path: doc.Path, source: src, doc: doc, lines: linesOf(doc), beside: beside, unknown: old}
	if _, both := oldKey(doc, fleetKey); both {
		return nil, f.errAt(f.line("project"), "project and fleet are both set: fleet is its name now, so delete project")
	}
	if err := f.strayInAgents(); err != nil {
		return nil, err
	}
	found, err := spec.Bind(&doc, f)
	if err != nil {
		return nil, err
	}
	if err := f.tell(found); err != nil {
		return nil, err
	}
	if err := f.readRuntime(); err != nil {
		return nil, err
	}
	f.addEntries()
	f.foldStates()
	f.filed = f.fileKinds()
	if row, ok := f.lines["verdicts"]; ok {
		return nil, f.errAt(row, "verdicts is no longer a key: nothing reads it, so delete it")
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	// A kind's file and an agent's own are where their settings live
	// (v0.4.0): every reader of the roster sees them as it saw the blocks.
	f.Kinds = append(f.Kinds, f.filed...)
	f.agentFiles()
	return f, nil
}

// fleetKey is the key that names the fleet, "project" until 0.6.
const fleetKey = "fleet"

// oldKey is the place at the top of doc of the key now replaces, and whether
// doc sets it, however its letters are cased, as every key is read.
func oldKey(doc spec.Doc, now string) (int, bool) {
	at := slices.IndexFunc(doc.Root.Entries, func(e spec.Entry) bool {
		row, ok := retired.Find(retired.Key, strings.ToLower(e.Key))
		return ok && row.Warns && row.New == now
	})
	return at, at >= 0
}

// renamed is doc with the fleet's old key under its new name, and the
// warning that says so. A doc that sets both keeps both, for Build to refuse.
func renamed(doc spec.Doc) (spec.Doc, []keyclass.Unknown) {
	at, old := oldKey(doc, fleetKey)
	if !old || slices.ContainsFunc(doc.Root.Entries, func(e spec.Entry) bool { return strings.EqualFold(e.Key, fleetKey) }) {
		return doc, nil
	}
	e := doc.Root.Entries[at]
	row, _ := retired.Find(retired.Key, strings.ToLower(e.Key))
	doc.Root.Entries = slices.Clone(doc.Root.Entries)
	doc.Root.Entries[at].Key = fleetKey
	return doc, []keyclass.Unknown{{Line: e.Value.Line, Msg: row.Line()}}
}

// tell keeps each of found that is a warning and returns the rest as errors,
// in the file's order.
//
// A key skein does not know is a typo until proven otherwise. In the
// security class it is refused, since a typo read as the default leaves a
// guard off; any other is a warning, read past, so a roster written for a
// newer skein still reads here. [defaults] is a map: config checks
// its keys, with the nearest name. A value of the wrong kind is refused.
func (f *Formation) tell(found []spec.Finding) error {
	var all []told
	for _, x := range found {
		all = append(all, toldOf(f.doc, x)...)
	}
	slices.SortStableFunc(all, func(a, b told) int { return a.line - b.line })
	var errs []error
	gone := map[string]bool{}
	for _, t := range all {
		if t.wrong != "" {
			errs = append(errs, f.errAt(t.line, "%s", t.wrong))
			continue
		}
		if path, msg, ok := removedKey(t.key); ok {
			if !gone[path] {
				gone[path] = true
				errs = append(errs, f.errAt(t.line, "%s", msg))
			}
			continue
		}
		msg := strings.Join(t.key, ".") + " is not a key skein knows"
		near := nearest.Key(Formation{}, t.key)
		if near != "" {
			msg += ". Did you mean " + near + "?"
		}
		if keyclass.Refused(t.key, near) {
			errs = append(errs, f.errAt(t.line, "%s", msg))
			continue
		}
		f.unknown = append(f.unknown, keyclass.Unknown{Line: t.line, Msg: msg})
	}
	return errors.Join(errs...)
}

// A told is one thing to say of a row: what is wrong with its value, or "" for
// a key skein does not know.
type told struct {
	row
	wrong string
}

// toldOf is what to tell of x, one finding of doc.
func toldOf(doc spec.Doc, x spec.Finding) []told {
	key, v := locate(doc, x.Path)
	if x.Want == "" {
		var out []told
		for _, r := range unknownIn(key, v, x.Line) {
			out = append(out, told{row: r})
		}
		return out
	}
	x.Path = strings.Join(key, ".")
	msg := x.String()
	if x.Path == "launcher" && v.Kind == spec.ValueTable {
		msg = LauncherIsTheMachines()
	}
	return []told{{row: row{key, x.Line}, wrong: msg}}
}

// LauncherIsTheMachines is the refusal of a [launcher] table, the machine's
// shape, written in a roster.
func LauncherIsTheMachines() string {
	return "[launcher] is a table of machine.toml's: " + SSHIsTheMachines()
}

// A row is a key of the file, its whole path without an [[x]] block's index,
// and its line.
type row struct {
	key  []string
	line int
}

// unknownIn is what to tell of v, the value of a key no field takes. A table
// is told by each header that opens it or a table in it, so [teamz.core] is
// told whole and not as teamz; one written inline is told once, by its key;
// and one a dotted key opened is told by each key under it, whole, so the
// class of teamz.core.max is read from max and not from teamz.
func unknownIn(key []string, v spec.Value, line int) []row {
	tables := v.Tables
	if v.Kind == spec.ValueTable {
		tables = []*spec.Table{v.Table}
	}
	var out []row
	for _, t := range tables {
		if t == nil {
			continue
		}
		if t.Header {
			out = append(out, row{key, t.Line})
		}
		dotted := v.Kind == spec.ValueTable && !t.Header && !t.Inline
		for _, e := range t.Entries {
			if dotted || opened(e.Value) {
				out = append(out, unknownIn(append(slices.Clip(key), e.Key), e.Value, e.Value.Line)...)
			}
		}
	}
	if len(out) == 0 {
		return []row{{key, line}}
	}
	return out
}

// opened is whether a header opens v or a table in it.
func opened(v spec.Value) bool {
	tables := v.Tables
	if v.Kind == spec.ValueTable {
		tables = []*spec.Table{v.Table}
	}
	return slices.ContainsFunc(tables, func(t *spec.Table) bool {
		return t != nil && (t.Header || slices.ContainsFunc(t.Entries, func(e spec.Entry) bool { return opened(e.Value) }))
	})
}

// locate is the key at a finding's path in doc, each part as the file means
// it and a list's index left out, and its value.
func locate(doc spec.Doc, path string) ([]string, spec.Value) {
	var key []string
	at := spec.Value{Kind: spec.ValueTable, Table: &doc.Root}
	for path != "" {
		var part string
		part, path = cutKey(path)
		i, err := strconv.Atoi(part)
		switch {
		case err == nil && at.Kind == spec.ValueTables && i < len(at.Tables):
			at = spec.Value{Kind: spec.ValueTable, Table: at.Tables[i]}
		case err == nil && at.Kind == spec.ValueList && i < len(at.List):
			at = at.List[i]
		default:
			key = append(key, part)
			at, _ = at.Table.Get(part)
		}
	}
	return key, at
}

// cutKey is the first key of a finding's path, its quotes read as TOML's, and
// the path after it.
func cutKey(path string) (key, rest string) {
	if q, err := strconv.QuotedPrefix(path); err == nil {
		if key, err = strconv.Unquote(q); err == nil {
			return key, strings.TrimPrefix(path[len(q):], ".")
		}
	}
	key, rest, _ = strings.Cut(path, ".")
	return key, rest
}

// linesOf is the line of each key of doc by its path, as LineOf reads them:
// the keys joined with dots, an [[x]] block's as x[0].k.
func linesOf(doc spec.Doc) map[string]int {
	out := map[string]int{}
	set := func(path string, line int) {
		if _, ok := out[path]; !ok && line > 0 {
			out[path] = line
		}
	}
	var walk func(under string, t *spec.Table)
	walk = func(under string, t *spec.Table) {
		if t == nil {
			return
		}
		for _, e := range t.Entries {
			path := under + e.Key
			set(path, e.Value.Line)
			walk(path+".", e.Value.Table)
			for i, b := range e.Value.Tables {
				at := path + "[" + strconv.Itoa(i) + "]"
				if b != nil {
					set(at, b.Line)
				}
				walk(at+".", b)
			}
		}
	}
	walk("", &doc.Root)
	return out
}

// table is the table at key in the file, nil where there is none.
func (f *Formation) table(key ...string) *spec.Table {
	t := &f.doc.Root
	for _, k := range key {
		v, _ := t.Get(k)
		if t = v.Table; t == nil {
			return nil
		}
	}
	return t
}
