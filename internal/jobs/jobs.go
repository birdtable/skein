// Package jobs is the machine's job slots: a
// [jobs.<name>] in machine.toml names how many of a heavy job may run at
// once across every project, and skein job <name> -- <command> holds one
// slot for the command's life.
//
// The slots themselves, their files, their locks and the ticket queue, are
// the machine adapter's (internal/adapters/machine, slots.go):
// a holder that dies lets its slot go, and waiters take it
// in priority then arrival order. This package keeps the policy: which
// command needs a slot (match.go), who goes first, E2E, the proof of
// record, by default, and what skein job prints.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// Dir is the folder of job name's slots: <state>/jobs/<name>, in d's
// state folder.
func Dir(d paths.Dirs, name string) (string, error) {
	if !nameOK(name) {
		return "", fmt.Errorf("%q is not a job's name: lower case letters, digits and -", name)
	}
	if d.State == "" {
		return "", errNoState
	}
	return filepath.Join(d.State, "jobs", name), nil
}

// errNoState is a Dirs with no state folder: the home and XDG_STATE_HOME
// were not read.
var errNoState = errors.New("skein's state folder is not known")

// DirOf is the folder of the slots job name, as machine.toml says j, waits
// for: its pool's, where a [pools.<name>] holds it, or its own.
func DirOf(d paths.Dirs, name string, j roster.Job) (string, error) { return Dir(d, j.Queue(name)) }

func nameOK(s string) bool {
	if s == "" || len(s) > 40 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// A Holder is who holds or waits for a slot, as a person reads it.
type Holder = kspec.SlotHolder

// A Spec is one wait for a slot.
type Spec = kspec.SlotSpec

// Status is a job's slots and its queue, read now.
type Status = kspec.SlotStatus

// slots are the machine's slots (kspec: this package's tests name a helper spec): the adapter's pool, through the
// forward internal/machine holds (its layer's import).
var slots kspec.Slots = machine.JobPool{} //nolint:gochecknoglobals // test seam: the machine's slots, as one value

// unreadCommand is the Command of a holder whose file can't be read: Read
// says so, and Stop refuses it.
const unreadCommand = kspec.SlotUnread

// Held is a slot this process holds, and only this process: the lock is
// never handed to the command, so the slot lives as long as skein job does
// and no longer.
type Held struct {
	Slot int
	// mu keeps the tree's record and the progress samples (Watch) apart.
	mu sync.Mutex
	s  kspec.HeldSlot
	// holder is what the slot says, kept to write it again.
	holder Holder
	// around is that the slot is held by the run this one was started inside
	// (Nested): it is that run's to write and to let go.
	around bool
}

// mark is the slot h holds as its run is told it (slotMark), "" for none.
func (h *Held) mark() string {
	if h == nil {
		return ""
	}
	return slotMark(h.holder.Job, h.Slot, h.holder.PID)
}

// RecordTree writes the id of the command's tree into the slot, beside who
// holds it, so Stop can end the run by its tree and by nothing else. An empty id is refused.
func (h *Held) RecordTree(id string) error {
	if h == nil {
		return errors.New("no slot is held")
	}
	if id == "" {
		return errors.New("no tree id to record")
	}
	if h.around {
		return nil // the holder's own tree is recorded, and holds this one
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.s == nil {
		return errors.New("no slot is held")
	}
	h.holder.Tree = id
	return h.s.Record(h.holder)
}

// Release lets the slot go.
func (h *Held) Release() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.s == nil {
		return nil
	}
	err := h.s.Release()
	h.s = nil
	return err
}

// Acquire waits for a slot of s, in turn, until ctx ends.
func Acquire(ctx context.Context, s Spec) (*Held, error) {
	got, err := slots.Acquire(ctx, s)
	if err != nil {
		return nil, err
	}
	return &Held{Slot: got.Number(), s: got, holder: got.Holder()}, nil
}

// Read is who holds each of dir's slots and who waits, in turn. It takes
// no slot.
func Read(dir string, n int) (Status, error) { return slots.Read(dir, n) }
