package registry

// Register and Forget are the registry's writers: init, setup, up, start
// and projects call them, never a read nor a dry run. A second project under one name from
// another file is refused, naming both, since the two would share a state
// folder, a spool and bindings.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Register adds name at file, an absolute path, to the registry in d's
// state folder, and reports whether it wrote anything: an entry already
// there for the same file is left as it is.
func Register(d paths.Dirs, name, file string, now time.Time) (bool, error) {
	if d.State == "" {
		return false, errNoState
	}
	wrote, err := RegisterIn(d.State, name, file, now)
	if !errors.Is(err, spec.ErrEngineDown) || Up == nil {
		return wrote, err
	}
	if err := up(d); err != nil {
		return false, err
	}
	return RegisterIn(d.State, name, file, now)
}

// LookupToWrite is Lookup for a command that writes by its answer: it starts
// the Engine where it is down, as Register does, so a name is judged before
// the first write and not after it.
func LookupToWrite(d paths.Dirs, name string) (Entry, bool, error) {
	e, ok, err := Lookup(d, name)
	if !errors.Is(err, spec.ErrEngineDown) || Up == nil {
		return e, ok, err
	}
	if err := up(d); err != nil {
		return Entry{}, false, err
	}
	return Lookup(d, name)
}

// up is Up, which bounds its own wait: how long depends on what starts the
// Engine (spec.ServiceRestart.StartWait).
func up(d paths.Dirs) error { return Up(rootCtx, d) }

// Up starts the Engine of d's state folder and waits for its socket, as a
// command's start does; the binary wires it (cmd/internal/wire/wire_engineclient.go).
// A writer that finds the Engine not answering calls it once and writes
// again, and with none wired, or one that can't start it, the write
// refuses, naming why.
var Up func(ctx context.Context, d paths.Dirs) error //nolint:gochecknoglobals // wired by cmd/skein, as the clients of the Engine are

// Reserved is the machine scope's name, event.Machine: <state>/_machine is the machine's
// spool, so no project may take the name.
const Reserved = paths.MachineScope

// RegisterIn is Register under the state folder state.
func RegisterIn(state, name, file string, now time.Time) (bool, error) {
	if name == Reserved {
		return false, fmt.Errorf("a fleet cannot be called %s: it is the machine scope's spool folder, <state>/%s", name, Reserved)
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return false, err
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	}
	rows, err := rowsOf(state)
	if err != nil {
		return false, err
	}
	ctx, cancel := bounded(rowsWait)
	defer cancel()
	entries, err := rows.Projects(ctx)
	if err != nil {
		return false, fmt.Errorf("the list of fleets is not read: %w", err)
	}
	for _, e := range entries {
		if e.Name != name {
			continue
		}
		if e.File == abs {
			return false, nil
		}
		if _, err := os.Stat(e.File); err == nil {
			return false, fmt.Errorf("a fleet called %s is registered already, at %s, and %s is another: two fleets of one name would share a state folder", name, e.File, abs)
		}
		break // the old file is gone: this one takes the name
	}
	return true, rows.PutProject(ctx, spec.ProjectEntry{Name: name, File: abs, Registered: now.UTC().Truncate(time.Second)})
}

// Forget drops name from the registry and reports whether it was there. Its
// roster, its state folder and its spool are left as they are.
func Forget(d paths.Dirs, name string) (bool, error) {
	rows, err := rowsOf(d.State)
	if err != nil {
		return false, err
	}
	ctx, cancel := bounded(rowsWait)
	defer cancel()
	return rows.ForgetProject(ctx, name)
}
