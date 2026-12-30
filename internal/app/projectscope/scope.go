package projectscope

// Which project a command means, first match wins: --project, then
// --file, then SKEIN_PROJECT, then walking up to the first skein.toml, and
// otherwise every registered project.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/app/rostertree"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Ask is what the command was told.
type Ask struct {
	Project string // --project
	File    string // --file, "" when not given
	All     bool   // --all: skip straight to every project
	Env     string // SKEIN_PROJECT
	Cwd     string // where the walk up starts
	Home    string // the walk stops at its parent; "" for Dirs.Home
	// Dirs is skein's folders: the registry in its state folder, and the
	// person's home the walk stops under.
	Dirs paths.Dirs
}

// How is which rung of the scope's order chose it.
type How string

// The rungs.
const (
	ByProject How = "--project"
	ByFile    How = "--file"
	ByEnv     How = "SKEIN_PROJECT"
	ByWalk    How = "the folder"
	ByAll     How = "every fleet"
)

// Scope is the project a command means, or none for every project.
type Scope struct {
	How  How
	Name string // the project, "" for every project
	File string
}

// ErrUnknownProject is a --project the registry does not hold.
var ErrUnknownProject = errors.New("not a registered fleet")

// Resolve is a's scope. A --project the registry does not hold is an
// error, under --all as well, since --all decides the scope but a typo is
// still one; an SKEIN_PROJECT it does not hold falls through to the
// walk, since an agent's worktree outside the fleet repo is a read, not a typo.
func Resolve(a Ask) (Scope, error) {
	if a.Project != "" {
		e, ok, err := registry.Lookup(a.Dirs, a.Project)
		if err != nil {
			return Scope{}, err
		}
		if !ok {
			return Scope{}, fmt.Errorf("%s: %w", a.Project, ErrUnknownProject)
		}
		if !a.All {
			return Scope{How: ByProject, Name: e.Name, File: e.File}, nil
		}
	}
	if a.All {
		return Scope{How: ByAll}, nil
	}
	if a.File != "" {
		return named(a.Dirs, ByFile, a.File)
	}
	if a.Env != "" {
		if e, ok, err := registry.Lookup(a.Dirs, a.Env); err == nil && ok {
			return Scope{How: ByEnv, Name: e.Name, File: e.File}, nil
		}
	}
	home := a.Home
	if home == "" {
		home = a.Dirs.Home
	}
	if file := WalkUp(a.Cwd, home); file != "" {
		return named(a.Dirs, ByWalk, file)
	}
	return Scope{How: ByAll}, nil
}

// named is the scope of one file, by the project it names: a file that
// does not read is the caller's to report.
func named(d paths.Dirs, how How, file string) (Scope, error) {
	f, err := rostertree.LoadRoster(d, file)
	if err != nil {
		return Scope{How: how, File: file}, err
	}
	return Scope{How: how, Name: f.Project, File: file}, nil
}

// WalkUp is the first skein.toml from dir up, as git walks up to .git: it
// stops at the home folder's parent and at the root, and is "" when none is
// found. With no home it stops at the root.
func WalkUp(dir, home string) string {
	if dir == "" {
		return ""
	}
	stop := ""
	if home != "" {
		stop = filepath.Dir(filepath.Clean(home))
	}
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if stop != "" && d == stop {
			return ""
		}
		p := filepath.Join(d, domainroster.FileName)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
		if d == filepath.Dir(d) {
			return ""
		}
	}
}

// Served is every registered project, read again on each call so one
// registered after a view started appears, and the project s found when
// the registry does not hold it, or holds another file under its name. A
// state folder with no entry is not served: a leftover from a trial is no
// project.
func (s Scope) Served(d paths.Dirs) ([]Project, error) {
	ps, err := Registered(d)
	if err != nil {
		return nil, err
	}
	if s.File == "" || s.Name == "" {
		return ps, nil
	}
	for i, p := range ps {
		if p.Name == s.Name && p.File == s.File {
			return ps, nil
		} else if p.Name == s.Name {
			ps = append(ps[:i], ps[i+1:]...)
			break
		}
	}
	f, err := rostertree.LoadRoster(d, s.File)
	p := Project{Name: s.Name, File: s.File, Status: Unregistered, Formation: f,
		Err: fmt.Errorf("%s is not in the registry; a command that changes things registers it", s.File)}
	if err != nil {
		p.Status, p.Formation, p.Err = Unreadable, nil, err
	}
	return append(ps, p), nil
}
