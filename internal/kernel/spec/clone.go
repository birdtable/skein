package spec

import (
	"context"
	"errors"
)

// A Cloner makes dst a copy-on-write clone of the folder src: the same
// files at once, sharing their blocks until one is written. A repo's
// setup step keeps one warm install per hash of its inputs and clones it
// into each worktree (formation.Setup).
type Cloner interface {
	// Clone makes dst, which must not exist, a clone of src. A dst half
	// made is removed. ErrNoClone is a disk, or a pair of volumes, that
	// can't clone; nothing is copied then.
	Clone(ctx context.Context, src, dst string) error
}

// ErrNoClone is a Clone the disk can't make: the caller makes the folder
// another way (it runs the setup step itself).
var ErrNoClone = errors.New("this disk makes no copy-on-write clone")

// SetCloner wires c as the build's cloner and returns a function that puts
// back what was wired before, for a test's cleanup.
func (l *Launchers) SetCloner(c Cloner) (restore func()) { return wire(l, &l.cloner, c) }

// Cloner is the build's cloner, nil where it wired none.
func (l *Launchers) Cloner() Cloner {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cloner
}
