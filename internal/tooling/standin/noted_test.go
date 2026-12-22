package standin

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
)

// A pid is ended only while it is still the process that was noted: one
// given to another program since, one gone, and one whose start cannot be
// read never reach the end, and the unread ones are named. The reads and the
// end are stood in for, so nothing is signalled.
//
// What it costs when this fails: a test's cleanup ends a person's own
// program, and its children, that was given a dead process's pid.
func TestOnlyTheNotedProcessIsEnded(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's reads and end
	born, err := gp.StartOf(os.Getpid()) // a start to compare, read of this process
	if err != nil {
		t.Fatal(err)
	}
	other := gp.Born{}
	unread := errors.New("access denied")
	type read struct {
		born gp.Born
		err  error
	}
	for _, c := range []struct { //nolint:paralleltest // serial: each case swaps the same seams
		name        string
		noted, then read
		ends        bool
		named       bool
		gone        bool
	}{
		{"the same process", read{born: born}, read{born: born}, true, false, false},
		{"the pid given to another", read{born: born}, read{born: other}, false, false, true},
		{"gone", read{born: born}, read{err: gp.ErrNoProcess}, false, false, true},
		{"unread when noted", read{err: unread}, read{born: born}, false, true, false},
		{"unread at the end", read{born: born}, read{err: unread}, false, true, false},
		{"gone when noted", read{err: gp.ErrNoProcess}, read{born: born}, false, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			wasStart, wasEnd := startOf, endTree
			t.Cleanup(func() { startOf, endTree = wasStart, wasEnd })
			now := c.noted
			startOf = func(int) (gp.Born, error) { return now.born, now.err }
			var ended []int
			endTree = func(pid int, _ time.Duration) (gp.TreeEnd, error) {
				ended = append(ended, pid)
				return gp.TreeEnd{}, nil
			}
			n := Note(4321)
			now = c.then
			if got := n.Gone(); got != c.gone {
				t.Errorf("Gone = %v, want %v", got, c.gone)
			}
			_, err := n.End(time.Second)
			if want := map[bool][]int{true: {4321}}[c.ends]; !slices.Equal(ended, want) {
				t.Errorf("ended %v, want %v", ended, want)
			}
			if errors.Is(err, ErrStartUnread) != c.named {
				t.Errorf("End = %v; want it named as unread: %v", err, c.named)
			}
		})
	}
}
