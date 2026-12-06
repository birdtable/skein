package spec

// The policy floor's managed file is the runtime's (D7, #1859):
// its bytes, the admin location it goes to and its writer, so nothing above
// the adapter names the runtime's file. The writer runs only where
// machine.toml's [floor] write turns it on (operator, 6 Dec): it writes
// where the person running skein may already write, runs no command for it
// and asks for no sudo (R6).

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec/floor"
)

// ErrUnwritable is a managed file skein can't write at its admin location:
// the folder is not there, or is not the person's to write. Its error names
// the path and what a person does; skein never raises its rights for it (R6).
var ErrUnwritable = errors.New("unwritable")

// A FloorRenderer is a runtime's managed file, as a person installs it or
// as skein writes it where it may.
type FloorRenderer interface {
	// ManagedFile is the file's bytes for the floor's values.
	ManagedFile(v floor.Values) []byte
	// ManagedAt is where the runtime reads the file on goos (a GOOS name),
	// "" on a system it names no admin location for.
	ManagedAt(goos string) string
	// WriteManaged writes b at path, whole or not at all, or returns
	// ErrUnwritable where its folder is not the person's to write.
	WriteManaged(path string, b []byte) error
}

// RuntimeFloor is the managed file of the runtime called name, or
// ErrNotRegistered naming both.
func (l *Launchers) RuntimeFloor(name string) (FloorRenderer, error) {
	return runtimeCap(l, name, "managed file", func(c RuntimeCaps) FloorRenderer { return c.Floor })
}
