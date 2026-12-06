// Package registry is the list of projects on this machine:
// projects.toml in skein's state folder, and the rule that picks the
// project a command means. Reading is here; Register (register.go) is the
// one writer, which setup, up and start call with --apply.
package registry

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// FileName is the registry, in skein's state folder.
const FileName = "projects.toml"

// An Entry is one [project.<name>].
type Entry struct {
	Name       string    `toml:"-"`
	File       string    `toml:"file"`
	Registered time.Time `toml:"registered"`
}

// The statuses a project has in the overview. Unreadable is a file
// that is there and fails check: shown with what is wrong, never dropped.
const (
	OK           = "ok"
	Missing      = "missing"
	Renamed      = "renamed"
	Unreadable   = "unreadable"
	Unregistered = "unregistered"
)

// A Project is one project as the overview shows it: its entry, its roster
// where the file reads, and its status.
type Project struct {
	Name      string
	File      string
	Status    string
	Formation *formation.Formation
	// Err is why the file could not be used, for every status but ok.
	Err error
}

// Path is the registry's file, in d's state folder.
func Path(d paths.Dirs) (string, error) {
	if d.State == "" {
		return "", errNoState
	}
	return filepath.Join(d.State, FileName), nil
}

// errNoState is a Dirs with no state folder: the home and XDG_STATE_HOME
// were not read.
var errNoState = errors.New("skein's state folder is not known")

// Read is every entry, by name. A missing registry is no projects, not an
// error: nothing has registered one yet.
func Read(d paths.Dirs) ([]Entry, error) {
	path, err := Path(d)
	if err != nil {
		return nil, err
	}
	return ReadFile(path)
}

// ReadFile is Read from path.
func ReadFile(path string) ([]Entry, error) {
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state file
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Project map[string]Entry `toml:"project"`
	}
	if err := toml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	out := make([]Entry, 0, len(doc.Project))
	for name, e := range doc.Project {
		e.Name = name
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Lookup is the entry called name.
func Lookup(d paths.Dirs, name string) (Entry, bool, error) {
	entries, err := Read(d)
	if err != nil {
		return Entry{}, false, err
	}
	for _, e := range entries {
		if e.Name == name {
			return e, true, nil
		}
	}
	return Entry{}, false, nil
}

// Find is the entry named name among entries, which one Read gave.
func Find(entries []Entry, name string) (Entry, bool) {
	for _, e := range entries {
		if e.Name == name {
			return e, true
		}
	}
	return Entry{}, false
}

// Open is e as the overview shows it: ok, missing, renamed or unreadable.
func Open(d paths.Dirs, e Entry) Project {
	p := Project{Name: e.Name, File: e.File}
	f, err := formation.Load(d, e.File)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		p.Status, p.Err = Missing, fmt.Errorf("%s is not there any more", e.File)
	case err != nil:
		p.Status, p.Err = Unreadable, err
	case f.Project != e.Name:
		p.Status, p.Err = Renamed, fmt.Errorf("%s names the project %s now", e.File, f.Project)
		p.Formation = f
	default:
		p.Status, p.Formation = OK, f
	}
	return p
}

// Registered is every project projects.toml holds, opened, sorted: what
// the view's home lists. A state folder with no entry is not one of them.
func Registered(d paths.Dirs) ([]Project, error) {
	entries, err := Read(d)
	if err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(entries))
	for _, e := range entries {
		out = append(out, Open(d, e))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Projects is every registered project, opened, and every folder of the
// state folder that has a spool and no entry, as unregistered. Names
// are sorted, and none is ever dropped.
func Projects(d paths.Dirs) ([]Project, error) {
	out, err := Registered(d)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, p := range out {
		seen[p.Name] = true
	}
	dir := d.State
	folders, _ := os.ReadDir(dir) //nolint:errcheck // no state folder: nothing unregistered
	for _, d := range folders {
		if !d.IsDir() || seen[d.Name()] {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, d.Name(), "events")); err == nil {
			out = append(out, Project{Name: d.Name(), Status: Unregistered,
				Err: fmt.Errorf("a spool at %s and no entry in %s", filepath.Join(dir, d.Name()), FileName)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
