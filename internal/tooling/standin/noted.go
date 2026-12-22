package standin

import (
	"errors"
	"fmt"
	"time"

	gp "github.com/birdtable/go-proc/proc"
)

// ErrStartUnread is a process left alone because its start could not be read.
var ErrStartUnread = errors.New("its start could not be read, so it was left alone")

// Noted is a process a test means to end later: its pid, and its start as it
// was read while the pid was known to be that process's. go-proc's EndTree
// reads the pid when it is called, so a pid that ended and was given to
// another program in between would end that program and its children.
type Noted struct {
	PID  int
	born gp.Born
	err  error
}

// The reads and the end, as variables so a test signals nothing.
var (
	startOf = gp.StartOf //nolint:gochecknoglobals // test seam
	endTree = gp.EndTree //nolint:gochecknoglobals // test seam
)

// Note reads pid's start, to hold a later End to this process.
func Note(pid int) Noted {
	born, err := startOf(pid)
	return Noted{PID: pid, born: born, err: err}
}

// End ends the noted process and its tree, as go-proc's EndTree does, only
// where the start read right before is the noted one. A process that is gone,
// or whose pid another now has, is nothing to end; one whose start could not
// be read, then or now, is left alone with ErrStartUnread, naming its pid.
func (n Noted) End(grace time.Duration) (gp.TreeEnd, error) {
	if errors.Is(n.err, gp.ErrNoProcess) {
		return gp.TreeEnd{}, nil
	}
	if n.err != nil {
		return gp.TreeEnd{}, fmt.Errorf("process %d: %w: %w", n.PID, ErrStartUnread, n.err)
	}
	now, err := startOf(n.PID)
	switch {
	case errors.Is(err, gp.ErrNoProcess):
		return gp.TreeEnd{}, nil
	case err != nil:
		return gp.TreeEnd{}, fmt.Errorf("process %d: %w: %w", n.PID, ErrStartUnread, err)
	case !now.Equal(n.born):
		return gp.TreeEnd{}, nil
	}
	return endTree(n.PID, grace)
}

// Gone is whether the noted process no longer runs, by reading alone: none
// has its pid, or one with another start does. A start not read, then or
// now, is not taken for gone.
func (n Noted) Gone() bool {
	if n.err != nil {
		return errors.Is(n.err, gp.ErrNoProcess)
	}
	now, err := startOf(n.PID)
	if err != nil {
		return errors.Is(err, gp.ErrNoProcess)
	}
	return !now.Equal(n.born)
}
