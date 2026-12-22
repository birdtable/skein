package spec

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A Machine is what the operating system says of the host (R5): the
// internal/adapters/machine reader fills it, and the guards and the view read it.
// A figure the OS did not give is nil, never 0.
type Machine struct {
	// RAM is total memory in bytes; Cores the logical CPUs.
	RAM   int64
	Cores int
	// Swap is swap in use. Used is memory in use.
	Swap, Used *int64
	// Available and Pressure are skein's own readings, never a library's:
	// gopsutil's Available runs 2 GB (10% of RAM) above skein's sum on
	// macOS and it has no pressure level at all.
	Available *int64
	Pressure  Pressure
	// Boot is when the machine last booted.
	Boot *time.Time
	// WSL is whether the machine runs under WSL, from the kernel's own
	// version line (ruling 23), Unread when that can't be read.
	WSL Tri
}

// ErrBusy is a lock another holder keeps, answered when the caller would
// not wait, or would not wait longer.
var ErrBusy = errors.New("the lock is held by another")

// A Locker is the machine's one file-lock primitive (resolution c014): a
// lock on path, held for the holder's life, so a process that dies however
// it dies lets it go, as a job's slot and a project's watch need. A wait of
// 0 answers ErrBusy at once; a longer one tries until it passes.
type Locker interface {
	Lock(path string, wait time.Duration) (Held, error)
}

// A Held is a lock a Locker gave. Release lets it go; a second Release
// does nothing.
type Held interface {
	Release() error
}

// GPUMemory is the machine's GPU memory, every GPU's summed, as the OS
// tool reads it: what a model on the machine (class local) can be given
// beside memory. A machine without a readable GPU is Unread, with why, and
// Total and Free nil: never 0 (R5).
type GPUMemory struct {
	Devices     int
	Total, Free *int64
	Unread      string
}

// A Derived is the machine cap and the memory floor read off the machine
// itself, for a machine.toml that names neither (R4, resolution a003), with
// the cores and memory they came from. Unread says why there are none: then
// Cap and Floor are nil, never 0 (R5).
type Derived struct {
	Cap    *int
	Floor  *int64
	Cores  int
	RAM    int64
	Why    string
	Unread string
}

// A DeriveRule is the numbers a machine's cap and floor are derived by. A
// field left at 0 is the default; machine.toml's [memory] overrides each
// (per_agent, floor_fraction, floor_min, agents_per_core).
type DeriveRule struct {
	// PerAgent is the memory an agent is given above the floor.
	PerAgent int64
	// FloorFraction is the share of total memory kept free, such as 0.1.
	FloorFraction float64
	// FloorMin is the least memory kept free.
	FloorMin int64
	// AgentsPerCore is how many agents a core carries.
	AgentsPerCore int
}

// The machine's heavy-job slots: a [jobs.<name>] in
// machine.toml names how many of a heavy job may run at once across every
// project, and the machine adapter holds them. These are
// the values that cross: who holds or waits, one wait, and a read of a
// job's slots and queue.

// SlotUnread is the Command of a holder whose file could not be read: a
// read says so, and a stop refuses it (R9).
const SlotUnread = "unread"

// A SlotHolder is who holds or waits for a slot, as a person reads it.
type SlotHolder struct {
	Slot int `json:"slot"` // -1 while waiting
	// Job is the [jobs.<name>] the holder asked for: one of a pool's jobs
	// where the slots are a [pools.<name>]'s.
	Job      string `json:"job,omitempty"`
	Project  string `json:"project,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Priority int    `json:"priority"`
	PID      int    `json:"pid"`
	// Tree is the id of the tree skein job runs the command in, the one a
	// stop ends, across process groups: "" until it is recorded.
	Tree string `json:"tree,omitempty"`
	// Group is the process group an older skein job recorded instead,
	// which a stop still signals for one release: 0 in a slot that records
	// a Tree.
	Group   int    `json:"group,omitempty"`
	Command string `json:"command"`
	// Shell is the shell the command runs through, interactive, so its
	// startup files' functions apply: "" where the program runs itself.
	Shell string `json:"shell,omitempty"`
	// Unconfined is why the command may signal any process of the user's:
	// "" where it can't, and in a slot an older skein job wrote.
	Unconfined string    `json:"unconfined,omitempty"`
	Since      time.Time `json:"since"`
	// Progress is when the holder's command last used CPU time, as skein job
	// samples its tree once a minute: zero where no sample has read it, which
	// is never stalled (jobs.Stalled).
	Progress time.Time `json:"progress,omitzero"`
}

// A StalledSlot is a held slot whose run has used no CPU time for its job's
// stall_after (#396): the holder as the slot says it, the queue it holds a
// slot of, how long its run has been quiet, and how many wait behind it.
type StalledSlot struct {
	Holder  SlotHolder
	Queue   string
	Quiet   time.Duration
	Waiting int
	// Waiters are those waiting behind it, in turn, each as Who says it.
	Waiters []string
}

// QuietFor is how long the run has used no CPU time, to the minute, as
// skein job says it: "42m", "1h5m".
func (s StalledSlot) QuietFor() string {
	return strings.TrimSuffix(s.Quiet.Round(time.Minute).String(), "0s")
}

// An UnreadSlot is a held slot whose holder could not be read: whose it is
// and whether its run stalls are both unread, never quiet (#396).
type UnreadSlot struct {
	Queue string
	Slot  int
	Why   string
}

// Who is the holder as one word: project/agent, or the pid of a person's
// own shell.
func (h SlotHolder) Who() string {
	if h.Agent != "" {
		return h.Project + "/" + h.Agent
	}
	return "pid " + strconv.Itoa(h.PID)
}

// Process is the holder's process as skein job lists it: its pid and the
// tree skein job made for its command, the one skein job stop ends, so
// nobody reads them with ps; or the process group an
// older skein job recorded. A tree not yet recorded says so, never 0 (R5).
func (h SlotHolder) Process() string {
	if h.Tree != "" {
		return fmt.Sprintf("pid %d, tree %s", h.PID, h.Tree)
	}
	if h.Group <= 0 {
		return fmt.Sprintf("pid %d, tree not recorded yet", h.PID)
	}
	return fmt.Sprintf("pid %d, group %d", h.PID, h.Group)
}

// A SlotSpec is one wait for a slot of the job or pool whose slots are in
// Dir.
type SlotSpec struct {
	Dir   string
	Slots int
	// Holder is what the slot and the ticket say while it is held or
	// waited for.
	Holder SlotHolder
	// Poll is how often a waiter looks again: 200 ms when 0.
	Poll time.Duration
	// Waiting, when set, is told once that the wait has begun, with who
	// holds every slot and who waits ahead of this one, in turn.
	Waiting func(held, ahead []SlotHolder)
}

// A SlotStatus is a job's slots and its queue, read now.
type SlotStatus struct {
	Holders []SlotHolder `json:"holders"`
	Waiting []SlotHolder `json:"waiting"`
	Free    int          `json:"free"`
}

// A HeldSlot is a slot a Slots gave.
type HeldSlot interface {
	// Number is the slot's number, from 0.
	Number() int
	// Holder is what the slot says now: the spec's holder, its slot and
	// when it took it.
	Holder() SlotHolder
	// Record makes the slot say h, beside the lock: the tree a stop ends
	// is written this way.
	Record(h SlotHolder) error
	// Release lets the slot go; a second does nothing.
	Release() error
}

// Slots are the machine's heavy-job slots: a wait for one in priority,
// then arrival, order, and a read of who holds each and who waits. A
// holder that dies, however it dies, lets its slot go.
type Slots interface {
	// Acquire waits for a slot of s, in turn, until ctx ends.
	Acquire(ctx context.Context, s SlotSpec) (HeldSlot, error)
	// Read is who holds each of dir's slots and who waits, in turn. It
	// takes no slot.
	Read(dir string, slots int) (SlotStatus, error)
}

// A Sharing is what a machine's places are shared by.
type Sharing struct {
	// Cap is the count of agents' places, nil for none.
	Cap *int
	// Floors is each fleet's floor of them, by project.
	Floors map[string]int
	// Unread is why a cap the floors need could not be derived.
	Unread string
}
