package registry

// Register and Forget are the registry's writers: init, setup, up, start
// and projects call them with --apply, never a read. A second project under one name from
// another file is refused, naming both, since the two would share a state
// folder, a spool and bindings.

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	gwrite "github.com/birdtable/go-files/write"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/pelletier/go-toml/v2"
)

// Register adds name at file, an absolute path, to the registry in d's
// state folder, and reports whether it wrote anything: an entry already
// there for the same file is left as it is.
func Register(d paths.Dirs, name, file string, now time.Time) (bool, error) {
	if d.State == "" {
		return false, errNoState
	}
	return RegisterIn(d.State, name, file, now)
}

// Reserved is the machine scope's name, event.Machine: <state>/_machine is the machine's
// spool, so no project may take the name (#1370).
const Reserved = paths.MachineScope

// RegisterIn is Register under the state folder state.
func RegisterIn(state, name, file string, now time.Time) (bool, error) {
	if name == Reserved {
		return false, fmt.Errorf("a project cannot be called %s: it is the machine scope's spool folder, <state>/%s (#1370)", name, Reserved)
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return false, err
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	}
	path := filepath.Join(state, FileName)
	entries, err := ReadFile(path)
	if err != nil {
		return false, err
	}
	keep := make([]Entry, 0, len(entries)+1)
	for _, e := range entries {
		if e.Name == name {
			if e.File == abs {
				return false, nil
			}
			if _, err := os.Stat(e.File); err == nil {
				return false, fmt.Errorf("a project called %s is registered already, at %s, and %s is another: two projects of one name would share a state folder", name, e.File, abs)
			}
			continue // the old file is gone: this one takes the name
		}
		keep = append(keep, e)
	}
	keep = append(keep, Entry{Name: name, File: abs, Registered: now.UTC().Truncate(time.Second)})
	return true, writeAll(path, keep)
}

// Forget drops name from the registry and reports whether it was there. Its
// roster, its state folder and its spool are left as they are.
func Forget(d paths.Dirs, name string) (bool, error) {
	path, err := Path(d)
	if err != nil {
		return false, err
	}
	entries, err := ReadFile(path)
	if err != nil {
		return false, err
	}
	keep := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.Name != name {
			keep = append(keep, e)
		}
	}
	if len(keep) == len(entries) {
		return false, nil
	}
	return true, writeAll(path, keep)
}

// writeAll replaces the registry at path with entries.
func writeAll(path string, entries []Entry) error {
	doc := map[string]map[string]Entry{"project": {}}
	for _, e := range entries {
		doc["project"][e.Name] = e
	}
	b, err := toml.Marshal(doc)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return gwrite.File(path, b, gwrite.Mode(0o600))
}
