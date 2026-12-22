package standin

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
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
	// handleOf takes a handle on pid, which on Windows and Linux stays that
	// process's whatever becomes of the number.
	handleOf = func(pid int) (func(os.Signal) error, error) { //nolint:gochecknoglobals // test seam
		p, err := os.FindProcess(pid)
		if err != nil {
			return nil, err
		}
		return p.Signal, nil
	}
)

// Note reads pid's start, to hold a later End to this process.
func Note(pid int) Noted {
	born, err := startOf(pid)
	return Noted{PID: pid, born: born, err: err}
}

// NotedAs is the process pid whose start was read as born, for a caller that
// read it while the pid was known to be that process's.
func NotedAs(pid int, born gp.Born) Noted { return Noted{PID: pid, born: born} }

// Below is every process under root in table, one read of go-proc's Table,
// each noted with the start that read gave: nothing where the table's process
// at root's pid is not root.
func Below(root Noted, table map[int]gp.Proc) []Noted {
	if at, ok := table[root.PID]; !ok || !at.Born.Equal(root.born) {
		return nil
	}
	links := make(map[int]link, len(table))
	for pid, p := range table {
		links[pid] = link{ppid: p.PPID, started: p.Born.Time()}
	}
	var out []Noted
	for _, pid := range under(links, root.PID) {
		out = append(out, NotedAs(pid, table[pid].Born))
	}
	return out
}

// link is what a tree is read by: a process's parent pid and its start, the
// zero Time where the start was not read.
type link struct {
	ppid    int
	started time.Time
}

// under is the pids below root in table, in order. A process is below its
// parent pid's process only if both starts were read and it started no earlier:
// Windows keeps a parent's pid after the parent ends and gives it to another
// program, so a parent pid alone names a stranger's children as this one's.
func under(table map[int]link, root int) []int {
	in := map[int]bool{root: true}
	for added := true; added; {
		added = false
		for pid, p := range table {
			up, ok := table[p.ppid]
			if in[pid] || !in[p.ppid] || !ok || p.started.IsZero() || up.started.IsZero() || p.started.Before(up.started) {
				continue
			}
			in[pid], added = true, true
		}
	}
	delete(in, root)
	return slices.Sorted(maps.Keys(in))
}

// End ends the noted process and its tree, as go-proc's EndTree does, only
// where the start read right before is the noted one. A process that is gone,
// or whose pid another now has, is nothing to end; one whose start could not
// be read, then or now, is left alone with ErrStartUnread, naming its pid.
func (n Noted) End(grace time.Duration) (gp.TreeEnd, error) {
	if ok, err := n.running(); !ok {
		return gp.TreeEnd{}, err
	}
	return endTree(n.PID, grace)
}

// Signal sends sig to the noted process alone, os.Kill to kill it, under
// End's check. A process that is gone, or whose pid another now has, is
// os.ErrProcessDone.
func (n Noted) Signal(sig os.Signal) error {
	// The handle is taken before the start is read, so the two are one process.
	send, err := handleOf(n.PID)
	if err != nil {
		return fmt.Errorf("process %d: %w", n.PID, err)
	}
	ok, err := n.running()
	switch {
	case err != nil:
		return err
	case !ok:
		return fmt.Errorf("process %d: %w", n.PID, os.ErrProcessDone)
	}
	return send(sig)
}

// running is whether the pid still has the start it was noted with.
func (n Noted) running() (bool, error) {
	if errors.Is(n.err, gp.ErrNoProcess) {
		return false, nil
	}
	if n.err != nil {
		return false, fmt.Errorf("process %d: %w: %w", n.PID, ErrStartUnread, n.err)
	}
	now, err := startOf(n.PID)
	switch {
	case errors.Is(err, gp.ErrNoProcess):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("process %d: %w: %w", n.PID, ErrStartUnread, err)
	}
	return now.Equal(n.born), nil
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
