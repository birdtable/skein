package process

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Fleets are the fleets the engine owns, held in memory for the process's
// life: door's Keeper. A new process owns none. Where open is set, each
// fleet owned has its database open, in dbs.
type Fleets struct {
	mu    sync.Mutex
	owned map[string]spec.EngineFleet
	now   func() time.Time
	open  func(name string) (FleetDatabase, error)
	dbs   map[string]FleetDatabase
}

// NewFleets is a keeper that owns no fleet, now telling it the time a fleet
// is owned from.
func NewFleets(now func() time.Time) *Fleets {
	return &Fleets{owned: map[string]spec.EngineFleet{}, now: now, dbs: map[string]FleetDatabase{}}
}

// Own owns the fleet name, whose roster is file: an absolute, clean path to
// a file that is there. Owning a fleet owned with the same file again
// changes nothing; with another file it is refused, and the fleet is left
// as it was. A fleet is owned with its database open: one that can't be
// opened is refused, saying why, and the fleet is not owned.
func (f *Fleets) Own(name, file string) ([]spec.EngineFleet, error) {
	if !paths.IsName(name) {
		return nil, fmt.Errorf("%w: %q is not a name skein.toml allows a project", door.ErrInvalid, name)
	}
	if !filepath.IsAbs(file) || filepath.Clean(file) != file {
		return nil, fmt.Errorf("%w: the roster file %q is not an absolute, clean path", door.ErrInvalid, file)
	}
	fi, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("%w: the roster file %s can't be read: %w", door.ErrInvalid, file, err)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: the roster file %s is not a file", door.ErrInvalid, file)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if held, ok := f.owned[name]; ok && held.File != file {
		return nil, fmt.Errorf("%s is %w, %s: let it go first", name, door.ErrHeld, held.File)
	} else if !ok {
		if f.open != nil {
			db, err := f.open(name)
			if err != nil {
				return nil, fmt.Errorf("%s's database can't be opened, so this engine does not own it: %w", name, err)
			}
			f.dbs[name] = db
		}
		f.owned[name] = spec.EngineFleet{Name: name, File: file, Since: f.now().UTC()}
	}
	return f.list(), nil
}

// LetGo lets the fleet name go and closes its database. A fleet not owned
// is refused. A database that fails to close is said, and the fleet is let
// go all the same.
func (f *Fleets) LetGo(name string) ([]spec.EngineFleet, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.owned[name]; !ok {
		return nil, fmt.Errorf("%q is %w by this engine", name, door.ErrNotOwned)
	}
	delete(f.owned, name)
	if db, ok := f.dbs[name]; ok {
		delete(f.dbs, name)
		if err := db.Close(); err != nil {
			return nil, fmt.Errorf("%s is let go, and its database did not close: %w", name, err)
		}
	}
	return f.list(), nil
}

// Rows are the owned fleet name's rows, written through its database's one
// writer. A name skein.toml does not allow is refused, and so is a fleet
// not owned, or owned with no database open.
func (f *Fleets) Rows(name string) (door.Rows, error) {
	if !paths.IsName(name) {
		return nil, fmt.Errorf("%w: %q is not a name skein.toml allows a project", door.ErrInvalid, name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.owned[name]; !ok {
		return nil, fmt.Errorf("%q is %w by this engine, so its rows are not kept here", name, door.ErrNotOwned)
	}
	db, ok := f.dbs[name]
	if !ok {
		return nil, fmt.Errorf("%s is owned with no database open, so its rows can't be kept", name)
	}
	return db, nil
}

// closeAll closes every owned fleet's database, as the engine stops.
func (f *Fleets) closeAll() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var errs []error
	for name, db := range f.dbs {
		if err := db.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close %s's database: %w", name, err))
		}
		delete(f.dbs, name)
	}
	return errors.Join(errs...)
}

// Owned is every fleet owned, by name.
func (f *Fleets) Owned() []spec.EngineFleet {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.list()
}

// list is every fleet owned, by name; f.mu is held.
func (f *Fleets) list() []spec.EngineFleet {
	out := make([]spec.EngineFleet, 0, len(f.owned))
	for _, v := range f.owned {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b spec.EngineFleet) int { return strings.Compare(a.Name, b.Name) })
	return out
}
