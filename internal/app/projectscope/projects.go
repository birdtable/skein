// Package projectscope is the machine's projects with their rosters open, and
// the rule that picks the project a command means. The list itself is the
// registry's.
package projectscope

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/birdtable/skein/internal/app/rostertree"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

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
type Project = spec.OpenedProject[*domainroster.Formation]

// Open is e as the overview shows it: ok, missing, renamed or unreadable.
func Open(d paths.Dirs, e registry.Entry) Project {
	p := Project{Name: e.Name, File: e.File}
	f, err := rostertree.LoadRoster(d, e.File)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		p.Status, p.Err = Missing, fmt.Errorf("%s is not there any more", e.File)
	case err != nil:
		p.Status, p.Err = Unreadable, err
	case f.Project != e.Name:
		p.Status, p.Err = Renamed, fmt.Errorf("%s names the fleet %s now", e.File, f.Project)
		p.Formation = f
	default:
		p.Status, p.Formation = OK, f
	}
	return p
}

// Registered is every project the registry holds, opened, sorted: what
// the view's home lists. A state folder with no entry is not one of them.
func Registered(d paths.Dirs) ([]Project, error) {
	entries, err := registry.Read(d)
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

// Wire wires Projects as the build's spec.ProjectOpener.
func Wire() func() {
	return spec.RegisterProjectOpener(spec.ProjectOpener[*domainroster.Formation](Projects))
}
