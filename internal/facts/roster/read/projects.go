package read

// projects.toml, skein's list of the projects on this machine, read through
// File as every config file is, so the registry imports no TOML library to
// read it: each [project.<name>] with its roster's file, when it was
// registered, and the lines both were written on.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The keys of a [project.<name>] table, and the table that holds them.
const (
	keyProjects   = "project"
	keyFile       = "file"
	keyRegistered = "registered"
	levelState    = "state"
)

// A ProjectsDoc is projects.toml as read: Missing for a file that is not
// there, which is no projects and no fault, and its projects by name.
type ProjectsDoc struct {
	Path     string
	Missing  bool
	Projects []ProjectTable
}

// A ProjectTable is one [project.<name>]: its roster's file and when it was
// registered, zero where the table sets none, and the line of its header,
// its file and its registered time, 0 for a key it leaves out.
type ProjectTable struct {
	Name       string
	File       string
	Registered time.Time
	At         int
	FileLine   int
	SinceLine  int
}

// Projects reads the projects.toml at path. A file that is not there is
// Missing and no error. A file over MaxFile bytes, a syntax error, a
// [project] that is not a table of tables, and a file or registered of the
// wrong kind are errors naming the file and the line. Keys it does not know
// are left alone, as the registry always has. The projects are sorted by
// name.
func Projects(path string) (ProjectsDoc, error) {
	out := ProjectsDoc{Path: path}
	doc, err := File(path, levelState)
	if err != nil {
		return out, err
	}
	if doc.Missing {
		out.Missing = true
		return out, nil
	}
	v, ok := doc.Root.Get(keyProjects)
	if !ok {
		return out, nil
	}
	if v.Kind != spec.ValueTable {
		return out, fmt.Errorf("%s:%d: project is not a table of [project.<name>]: it holds %s", path, v.Line, aKind(v.Kind))
	}
	for _, e := range v.Table.Entries {
		p, err := projectOf(path, e)
		if err != nil {
			return out, err
		}
		out.Projects = append(out.Projects, p)
	}
	slices.SortFunc(out.Projects, func(a, b ProjectTable) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// projectOf is the [project.<name>] e, read from the file at path.
func projectOf(path string, e spec.Entry) (ProjectTable, error) {
	p := ProjectTable{Name: e.Key, At: e.Value.Line}
	if e.Value.Kind != spec.ValueTable {
		return p, fmt.Errorf("%s:%d: project.%s is not a table: it holds %s", path, e.Value.Line, e.Key, aKind(e.Value.Kind))
	}
	t := e.Value.Table
	if f, ok := t.Get(keyFile); ok {
		if f.Kind != spec.ValueString {
			return p, fmt.Errorf("%s:%d: project.%s file is not a string: it holds %s", path, f.Line, e.Key, aKind(f.Kind))
		}
		p.File, p.FileLine = f.Str, f.Line
	}
	if r, ok := t.Get(keyRegistered); ok {
		at, err := registeredAt(r)
		if err != nil {
			return p, fmt.Errorf("%s:%d: project.%s registered: %w", path, r.Line, e.Key, err)
		}
		p.Registered, p.SinceLine = at, r.Line
	}
	return p, nil
}

// registeredAt is a registered time as File keeps it: an offset datetime in
// RFC 3339, or a local one, a date or a date and time, read as UTC.
func registeredAt(v spec.Value) (time.Time, error) {
	if v.Kind != spec.ValueDatetime {
		return time.Time{}, fmt.Errorf("not a datetime: it holds %s", aKind(v.Kind))
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02"} {
		if t, err := time.Parse(layout, v.Str); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a date and time", v.Str)
}

// aKind is k with its article: "an integer", "a string".
func aKind(k spec.ValueKind) string {
	if strings.ContainsRune("aeiou", rune(k.String()[0])) {
		return "an " + k.String()
	}
	return "a " + k.String()
}
