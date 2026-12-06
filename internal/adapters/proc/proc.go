// Package proc reads the process table: whether a pid is running, and when
// it started, so a pid taken by another process after a session ended is not
// read as the session (R5). It reads through go-proc, never a program, and
// holds one thing: the idle-sleep hold for a session's pid (hold_awake,
// HoldAwake).
package proc

import (
	"errors"

	goproc "github.com/birdtable/go-proc/proc"
)

// ErrGone is a process that is not there.
var ErrGone = errors.New("no such process")

// Start is when pid started, as a session record writes it (FormatStart):
// lstart in UTC on macOS, the clock ticks on Linux, read by go-proc (#3544).
func Start(pid int) (string, error) {
	if pid <= 0 {
		return "", ErrGone
	}
	b, err := goproc.StartOf(pid)
	if errors.Is(err, goproc.ErrNoProcess) {
		return "", ErrGone
	}
	if err != nil {
		return "", err
	}
	if s := FormatStart(b); s != "" {
		return s, nil
	}
	return "", errors.New("the system gave no start for the process")
}
