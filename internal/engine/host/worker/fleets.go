package worker

// The fleets the Engine was handed: fleets.json in the Engine's own folder
// of skein's state, each project's roster's file and its worker's
// environment, by name. up --apply
// --watch hands a fleet over and down takes it back, each under the list's
// lock; the Engine only reads it. A watch is a person's choice (R1), so the
// Engine runs a worker for a listed fleet alone, never for every project
// the machine knows.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Folder is the Engine's own folder in skein's state folder state.
func Folder(state string) string { return filepath.Join(state, "engine") }

// ListFile is the list of fleets in the Engine's folder of state.
func ListFile(state string) string { return filepath.Join(Folder(state), "fleets.json") }

// list is the file's shape: each fleet's roster by its project's name.
type list struct {
	Fleet map[string]entry `json:"fleet"`
}

// entry is one fleet in the file.
type entry struct {
	File string            `json:"file"`
	Env  map[string]string `json:"env,omitempty"`
}

// List is the list of fleets at Path, as spec.FleetList.
type List struct{ Path string }

var _ spec.FleetList = List{}

// At is the list in skein's state folder state.
func At(state string) spec.FleetList { return List{Path: ListFile(state)} }

// Read is spec.FleetList's Read.
func (l List) Read() ([]spec.Fleet, error) { return Read(l.Path) }

// Hand is spec.FleetList's Hand.
func (l List) Hand(ctx context.Context, f spec.Fleet) (bool, error) { return Hand(ctx, l.Path, f) }

// Take is spec.FleetList's Take.
func (l List) Take(ctx context.Context, name string) (bool, error) { return Take(ctx, l.Path, name) }

// Read is every fleet the list at path names, by name. A list that is not
// there is no fleet: nothing was handed over yet.
func Read(path string) ([]spec.Fleet, error) {
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state file
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var l list
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	out := make([]spec.Fleet, 0, len(l.Fleet))
	for name, e := range l.Fleet {
		if !filepath.IsAbs(e.File) {
			return nil, fmt.Errorf("%s: fleet %s's file %q is not a full path", path, name, e.File)
		}
		out = append(out, spec.Fleet{Name: name, File: e.File, Env: e.Env})
	}
	slices.SortFunc(out, func(a, b spec.Fleet) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Hand puts f on the list at path, or its new file and environment in
// place of the ones listed, and is whether the list changed.
func Hand(ctx context.Context, path string, f spec.Fleet) (bool, error) {
	if f.Name == "" || !filepath.IsAbs(f.File) {
		return false, fmt.Errorf("a fleet is handed by its name and its roster's full path, not %q and %q", f.Name, f.File)
	}
	return edit(ctx, path, func(l map[string]entry) bool {
		if have, ok := l[f.Name]; ok && f.Same(spec.Fleet{Name: f.Name, File: have.File, Env: have.Env}) {
			return false
		}
		l[f.Name] = entry{File: f.File, Env: f.Env}
		return true
	})
}

// Take takes the fleet named name off the list at path, and is whether it
// was on it.
func Take(ctx context.Context, path, name string) (bool, error) {
	return edit(ctx, path, func(l map[string]entry) bool {
		if _, ok := l[name]; !ok {
			return false
		}
		delete(l, name)
		return true
	})
}

// lockWait is the longest a change to the list waits for another's, within
// its caller's ctx.
const lockWait = 10 * time.Second

// edit changes the list at path by change under its lock, and writes it
// whole when change says it changed.
func edit(ctx context.Context, path string, change func(map[string]entry) bool) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	held, err := lock.Wait(ctx, path+".lock", "")
	if err != nil {
		return false, fmt.Errorf("the list of fleets' lock: %w", err)
	}
	defer held.Release() //nolint:errcheck // the kernel lets it go when this process ends, whatever Release says
	have, err := Read(path)
	if err != nil {
		return false, err
	}
	l := list{Fleet: map[string]entry{}}
	for _, f := range have {
		l.Fleet[f.Name] = entry{File: f.File, Env: f.Env}
	}
	if !change(l.Fleet) {
		return false, nil
	}
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return false, err
	}
	return true, write.File(path, append(b, '\n'))
}
