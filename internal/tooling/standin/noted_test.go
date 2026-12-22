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
			wasStart, wasEnd, wasHandle := startOf, endTree, handleOf
			t.Cleanup(func() { startOf, endTree, handleOf = wasStart, wasEnd, wasHandle })
			now := c.noted
			startOf = func(int) (gp.Born, error) { return now.born, now.err }
			var ended []int
			endTree = func(pid int, _ time.Duration) (gp.TreeEnd, error) {
				ended = append(ended, pid)
				return gp.TreeEnd{}, nil
			}
			var sent []os.Signal
			handleOf = func(int) (func(os.Signal) error, error) {
				return func(sig os.Signal) error { sent = append(sent, sig); return nil }, nil
			}
			n := Note(4321)
			now = c.then
			if got := n.Gone(); got != c.gone {
				t.Errorf("Gone = %v, want %v", got, c.gone)
			}
			killed := n.Signal(os.Kill)
			if want := map[bool][]os.Signal{true: {os.Kill}}[c.ends]; !slices.Equal(sent, want) {
				t.Errorf("sent %v, want %v", sent, want)
			}
			if errors.Is(killed, ErrStartUnread) != c.named || errors.Is(killed, os.ErrProcessDone) != (!c.ends && !c.named) {
				t.Errorf("Signal = %v", killed)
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

// A process is below another only where its parent pid names it and it started
// no earlier, all the way down: a made table, so no process is read or ended.
//
// What it costs when this fails: a test's cleanup takes a program whose dead
// parent's pid was given to the test's process for its child, and ends it.
func TestAParentPidUsedAgainMakesNoChild(t *testing.T) {
	t.Parallel()
	at := func(s int) time.Time { return time.Unix(int64(s), 0) }
	table := map[int]link{
		100: {ppid: 1, started: at(50)},
		101: {ppid: 100, started: at(60)},
		102: {ppid: 101, started: at(60)}, // the same instant is not earlier
		// Older than 100: its parent had the pid before 100 was given it.
		200: {ppid: 100, started: at(10)},
		201: {ppid: 200, started: at(70)}, // and so is not below 100 either
		300: {ppid: 101, started: at(55)}, // older than its parent, a generation down
		400: {ppid: 100},                  // its start unread
		401: {ppid: 400, started: at(80)},
		500: {ppid: 1, started: at(90)},
	}
	if got, want := under(table, 100), []int{101, 102}; !slices.Equal(got, want) {
		t.Errorf("under 100 = %v, want %v", got, want)
	}
	unread := map[int]link{100: {ppid: 1}, 101: {ppid: 100, started: at(60)}}
	if got := under(unread, 100); len(got) != 0 {
		t.Errorf("under a root whose start is unread = %v, want none", got)
	}
}
