package spec

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// The process table: every
// process in one read, for the view, and whether a pid is
// still the process that wrote a record (R5). internal/adapters/proc fills
// the slot, through ps on macOS and /proc on Linux.

// A Processes reads the machine's processes.
type Processes interface {
	// ReadTable is every process, by pid, in one read.
	ReadTable() (ProcTable, error)
	// Alive is whether pid is still the process that started at start: a
	// pid another process took later is No, and one that can't be read is
	// Unread, never No (R5). An empty start is a live pid.
	Alive(pid int, start string) Tri
	// Tree is root and every process below it, from one read of the table.
	Tree(root int) ([]Proc, error)
}

// A Proc is one process, as the table read it.
type Proc struct {
	PID, PPID int
	Name      string // the program's base name, never its arguments
	// Start is the start time in the form a session record writes as procStart.
	Start string
	// Born is Start as a time, zero where the system gave none.
	Born time.Time
	RSS  int64   // resident bytes, shown and never summed
	CPU  float64 // a percent of one core, as ps reports it
	// Used is the CPU time, user and system, the process has used in its
	// life, and UsedRead whether the system gave it: an unread one is not 0.
	Used     time.Duration
	UsedRead bool
}

// A ProcTable is every process, by pid.
type ProcTable map[int]Proc

// Tree is root and every process below it, root first and the rest by pid.
// A process is listed once, under the nearest root above it.
func (t ProcTable) Tree(root int) []Proc {
	if _, ok := t[root]; !ok {
		return nil
	}
	kids := map[int][]int{}
	for pid, p := range t {
		if pid != p.PPID {
			kids[p.PPID] = append(kids[p.PPID], pid)
		}
	}
	out := []Proc{t[root]}
	seen := map[int]bool{root: true}
	var rest []Proc
	queue := []int{root}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, k := range kids[pid] {
			if seen[k] {
				continue
			}
			seen[k] = true
			rest = append(rest, t[k])
			queue = append(queue, k)
		}
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i].PID < rest[j].PID })
	return append(out, rest...)
}

// Alive is whether pid runs and started at start, so a pid another process
// took later is not read as the one that wrote a record. An empty start is
// a live pid, the most a record without one lets anyone say.
func (t ProcTable) Alive(pid int, start string) bool {
	p, ok := t[pid]
	if !ok {
		return false
	}
	return start == "" || strings.Join(strings.Fields(start), " ") == strings.Join(strings.Fields(p.Start), " ")
}

// A ProcArgs is one process of a named program and its command line, read
// for the runtime that names the program, which keeps only its own flags'
// values. The rest is dropped by that reader, never shown or
// logged: arguments are where secrets travel.
type ProcArgs struct {
	PID  int
	Argv []string
}

// An ArgsReader is a Processes that reads the command lines of one program:
// the live processes whose program's base name is program, read within
// ctx. It is an error only when the table could not be read at all.
type ArgsReader interface { //nolint:iface // port: implemented and asserted outside this package
	Args(ctx context.Context, program string) ([]ProcArgs, error)
}

// The build's process table is wired as spec.Wired's launchers are: cmd/skein's
// init registers it, one file per adapter (X-193), and the launch check reads
// it, so it is the process's own, not a value a caller holds.
var (
	procsMu sync.Mutex //nolint:gochecknoglobals // the build's one wiring seam, as Wired; cmd/skein's init fills it
	procs   Processes  //nolint:gochecknoglobals // the build's one wiring seam, as Wired; cmd/skein's init fills it
)

// RegisterProcesses wires p as the build's process table and returns a
// function that puts back what was wired before, for a test's cleanup. A
// build wires once.
func RegisterProcesses(p Processes) (restore func()) {
	procsMu.Lock()
	defer procsMu.Unlock()
	prev := procs
	procs = p
	return func() {
		procsMu.Lock()
		defer procsMu.Unlock()
		procs = prev
	}
}

// WiredProcesses is the process table the build wired, or ErrNotRegistered
// naming it.
func WiredProcesses() (Processes, error) {
	procsMu.Lock()
	defer procsMu.Unlock()
	if procs == nil {
		return nil, fmt.Errorf("the process table: %w", ErrNotRegistered)
	}
	return procs, nil
}

// ProcStartLayout is a start text where a record writes a time and no clock
// ticks: macOS's lstart, in UTC.
const ProcStartLayout = "Mon Jan _2 15:04:05 2006"

// SameProcStart is whether a and b, two start texts as a session record
// writes them (Proc.Start), name one start: the same words, however spaced,
// as lstart pads a day under 10. An empty text names no start.
func SameProcStart(a, b string) bool {
	a, b = strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " ")
	return a != "" && a == b
}
