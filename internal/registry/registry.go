// Package registry is the list of projects on this machine: the rows of
// the machine's database, which the Engine keeps, and the rule that picks the
// project a command means. Reading is here; Register (register.go) is the
// one writer, which setup, up and start call but in a dry run.
package registry

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Entry is one project the machine knows.
type Entry struct {
	Name       string
	File       string
	Registered time.Time
}

// The statuses a project has in the overview. Unreadable is a file
// that is there and fails check: shown with what is wrong, never dropped.
const (
	OK           = spec.ProjectOK
	Missing      = spec.ProjectMissing
	Renamed      = spec.ProjectRenamed
	Unreadable   = spec.ProjectUnreadable
	Unregistered = spec.ProjectUnregistered
)

// A Project is one project as the overview shows it: its entry, its roster
// where the file reads, and its status.
type Project = spec.OpenedProject[*formation.Formation]

// errNoState is a Dirs with no state folder: the home and XDG_STATE_HOME
// were not read.
var errNoState = errors.New("skein's state folder is not known")

// rowsWait is how long a read or a write of the registry waits for the
// Engine, which keeps it.
const rowsWait = 10 * time.Second

// rowsOf is the registry's rows under the state folder state, the Engine's
// machine database as the build wired it.
func rowsOf(state string) (spec.ProjectRows, error) {
	if state == "" {
		return nil, errNoState
	}
	return spec.WiredProjectRows(state)
}

// rootCtx is the context of a call its caller handed none: the registry's
// readers and writers take only the folders, and bound their own wait.
var rootCtx = context.Background() //nolint:gochecknoglobals,forbidigo // read only

// bounded is rootCtx for wait.
func bounded(wait time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(rootCtx, wait)
}

// Read is every entry, by name. Where no Engine ever ran, nothing has
// registered a project: none, not an error. Where one ran and does not
// answer, the registry is unread, and so is the error (R5).
func Read(d paths.Dirs) ([]Entry, error) {
	rows, err := rowsOf(d.State)
	if err != nil {
		return nil, err
	}
	ctx, cancel := bounded(rowsWait)
	defer cancel()
	got, err := rows.Projects(ctx)
	if err != nil {
		return nil, fmt.Errorf("the registry of projects under %s is not read: %w", d.State, err)
	}
	out := make([]Entry, 0, len(got))
	for _, e := range got {
		out = append(out, Entry{Name: e.Name, File: e.File, Registered: e.Registered})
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

// Registered is every project the registry holds, opened, sorted: what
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
				Err: fmt.Errorf("a spool at %s and no entry in the registry", filepath.Join(dir, d.Name()))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
