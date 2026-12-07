// Package bound is an agent's session binding for the surfaces: the hook,
// the commands and the view read and write it here, and the file is
// facts/binding's, since a surface reaches the facts through an application
// package. The importers of domain/state's binding are to switch to it, and
// that copy then goes.
package bound

import (
	"fmt"

	"github.com/birdtable/skein/internal/facts/binding"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A Binding is agents/<agent>/session.json.
type Binding = binding.Binding

// Who chose a session's home (Binding.AccountBy, SKEIN_ACCOUNT_BY).
const (
	AccountByCommand = binding.AccountByCommand
	AccountByRoster  = binding.AccountByRoster
)

// The binding's sources that are skein's, where SessionStart's are the runtime's.
const (
	SourceAdopt       = binding.SourceAdopt
	SourceAdoptClosed = binding.SourceAdoptClosed
)

// Schema is the shape this build writes.
const Schema = binding.Schema

// ErrNone is an agent whose binding is not there: read, and empty.
var ErrNone = binding.ErrNone

// Read is the agent's binding under d's state folder: ErrNone when it is not there, and any other
// failure unread.
func Read(d paths.Dirs, project, agent string) (Binding, error) {
	return binding.Read(d, project, agent)
}

// Write replaces the agent's binding whole, 0600 in folders 0700.
func Write(d paths.Dirs, b Binding) error { return binding.Write(d, b) }

// ClearAccountBy turns a command's choice of home into the roster's, for a
// stop that completed.
func ClearAccountBy(d paths.Dirs, project, agent string) error {
	return binding.ClearAccountBy(d, project, agent)
}

// RenameAgent moves an agent's state folder to its new name, writes the
// name into its binding, and moves the notes held for it to the new name.
func RenameAgent(d paths.Dirs, project, old, newName string) error {
	if err := binding.RenameAgent(d, project, old, newName); err != nil {
		return err
	}
	if _, err := inbox.Move(d, project, old, newName); err != nil {
		return fmt.Errorf("its folder moved, and the notes held for %s did not: %w", old, err)
	}
	return nil
}

// Cleared is whether agent's last SessionStart was a /clear, which minted a
// new session; a binding that cannot be read says no.
func Cleared(d paths.Dirs, project, agent string) bool {
	b, err := Read(d, project, agent)
	return err == nil && b.Source == "clear"
}
