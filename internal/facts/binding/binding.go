// Package binding holds the session binding file, agents/<agent>/session.json:
// which session an agent is, written by the SessionStart hook into skein's
// own state folder, never into the worktree. It is
// the one way to find an agent that works for every launcher. The file is
// a fact store, reached through app/bound; what a binding
// means, whether its process runs, is domain/state's.
package binding

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Binding is agents/<agent>/session.json: spec's value, which the
// domain's rules read too.
type Binding = spec.Binding

// Who chose a session's home (Binding.AccountBy, SKEIN_ACCOUNT_BY).
const (
	AccountByCommand = spec.AccountByCommand
	AccountByRoster  = spec.AccountByRoster
)

// Schema is the shape this build writes.
//
// Schema 2 adds the home, the account and who chose it. A schema 1
// binding is still read, with those unread.
const Schema = 2

// Write replaces the agent's binding whole, the file 0600 and every
// folder under the state folder 0700.
func Write(d paths.Dirs, b Binding) error {
	path, err := bindingPath(d, b.Project, b.Agent)
	if err != nil {
		return err
	}
	root := d.State
	// d is each folder from the binding's up to root, no longer the Dirs.
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(d, 0o700); err != nil {
			return err
		}
		if d == root || d == filepath.Dir(d) {
			break
		}
	}
	b.Schema = Schema
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return write.File(path, append(data, '\n'), write.Mode(0o600))
}

// ErrNone is an agent whose binding is not there: read, and empty.
var ErrNone = spec.ErrNoBinding

// Read is the agent's binding. A missing one is ErrNone; any
// other failure is unread, and the agent is unknown, never not started.
func Read(d paths.Dirs, project, agent string) (Binding, error) {
	path, err := bindingPath(d, project, agent)
	if err != nil {
		return Binding{}, err
	}
	data, err := readBinding(path)
	if errors.Is(err, os.ErrNotExist) {
		return Binding{}, ErrNone
	}
	if err != nil {
		return Binding{}, err
	}
	var b Binding
	if err := json.Unmarshal(data, &b); err != nil {
		return Binding{}, fmt.Errorf("%s: %w", path, err)
	}
	if b.Schema < 1 || b.Schema > Schema {
		return Binding{}, fmt.Errorf("%s is schema %d, and this skein reads 1 to %d", path, b.Schema, Schema)
	}
	return b, nil
}

// ClearAccountBy rewrites a binding whose home a command chose to say the
// roster chose it, for a stop that completed: the command's override covers
// the starts until each agent is stopped. Any other binding,
// and an agent with none, is left as it is. A park or an idle sleep does not
// call it, and the binding is never deleted, since a resume reads it.
func ClearAccountBy(d paths.Dirs, project, agent string) error {
	b, err := Read(d, project, agent)
	if errors.Is(err, ErrNone) || (err == nil && b.AccountBy != AccountByCommand) {
		return nil
	}
	if err != nil {
		return err
	}
	b.AccountBy = AccountByRoster
	return Write(d, b)
}

// SourceAdopt is the binding's source for a session adopt bound, where
// SessionStart's are the runtime's own.
const SourceAdopt = "adopt"

// SourceAdoptClosed is the source for a session adopt --closed bound: one
// that ended, found by its transcript. No process runs it, so it is a
// declared agent like any other, and its next start resumes the transcript
// the binding names, from wherever the agent's folder is.
const SourceAdoptClosed = "adopt-closed"

// RenameAgent moves project's agent old's state folder (its binding, scratch
// and inbox) to newName, and writes the new name into the binding. It is nothing
// to do when old has no folder, and an error when newName has one.
func RenameAgent(d paths.Dirs, project, old, newName string) error {
	from, err := bindingPath(d, project, old)
	if err != nil {
		return err
	}
	to, err := bindingPath(d, project, newName)
	if err != nil {
		return err
	}
	from, to = filepath.Dir(from), filepath.Dir(to)
	if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(to); err == nil {
		return fmt.Errorf("%s is there already", to)
	}
	if err := os.Rename(from, to); err != nil { //nolint:forbidigo // a move, not a write: go-files has none (ruled kept, #3472)
		return err
	}
	b, err := Read(d, project, newName)
	if errors.Is(err, ErrNone) {
		return nil
	}
	if err != nil {
		return err
	}
	b.Agent = newName
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	path, err := bindingPath(d, project, newName)
	if err != nil {
		return err
	}
	return write.File(path, append(data, '\n'), write.KeepMode())
}

// maxBinding is the most read of a binding: a few hundred bytes of JSON.
const maxBinding = 1 << 20

// readBinding is the binding at path, read beneath its agent's folder with
// no link followed at its name: skein writes it there itself, and an agent,
// which can reach the folder, has no reason to put a link or a pipe in its
// place. A pipe is refused at once, never waited on, and the cap is on the
// handle.
func readBinding(path string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close() //nolint:errcheck // read only
	return confine.ReadCapped(root, filepath.Base(path), maxBinding)
}

// bindingPath is project's agent's binding under d's state folder, refused
// for the zero Dirs of a run that could not read skein's folders.
func bindingPath(d paths.Dirs, project, agent string) (string, error) {
	if d.State == "" {
		return "", errNoState
	}
	return paths.BindingIn(d.State, project, agent)
}

var errNoState = errors.New("skein's state folder is not known")
