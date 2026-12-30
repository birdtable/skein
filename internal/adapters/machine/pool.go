package machine

// The machine's heavy-job slots: the
// slot files and the ticket queue under <state>/jobs/<name>, read and
// written here and nowhere else. internal/jobs keeps the policy: which
// command needs a slot, who goes first, and what skein job prints.
//
// A slot is go-files' lock.Slots below the folder: slot-N, held by the
// kernel's lock, which only skein job holds and never hands to its command, so a skein job that dies, however it dies, lets it go: no stale
// lock to clear, the way a pid file or a load threshold has (a pgrep
// that returned 0 freed the box falsely). Its holder is the note beside it,
// slot-N.json, written whole by a rename, and read without taking the slot. go-files keeps no queue, so the queue is skein's, on the same
// locks: each waiter holds a ticket in waiting/, a go-files lock named in
// priority then arrival order with its holder in the note beside it, so the
// slot goes to the first that asked unless one that matters more is
// waiting. A Read probes the slots and the tickets and holds none.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// JobPool is the machine's slots and their queue, the ones skein job holds.
type JobPool struct{}

var _ spec.Slots = JobPool{}

const (
	waitDir    = "waiting"
	slotPrefix = "slot-"
	noteExt    = ".json"
	maxPrio    = 999
	slotPoll   = 200 * time.Millisecond
	// ticketTake is how long a new ticket waits on its own lock: a Read's
	// probe holds it shared for an instant, and nobody else ever holds it.
	ticketTake = 5 * time.Second
	// maxCommand is the most of a command a note keeps: go-files refuses a
	// note over 64 KiB, and a byte can be six as JSON.
	maxCommand = 8 << 10
	// maxOlder is the most read of a holder written into the lock file,
	// whose command nothing cut.
	maxOlder = 4 << 20
)

// noted is h as a note keeps it: a long command cut, saying by how much.
func noted(h spec.SlotHolder) spec.SlotHolder {
	if len(h.Command) > maxCommand {
		n := maxCommand
		for !utf8.RuneStart(h.Command[n]) {
			n--
		}
		h.Command = fmt.Sprintf("%s [%d bytes cut]", h.Command[:n], len(h.Command)-n)
	}
	return h
}

// errBusy is every slot held, or another waiter ahead.
var errBusy = errors.New("every slot is held, or another is ahead")

// locking runs between a waiter's turn and its lock on a slot: a seam for
// the tests, which queue another waiter there.
var locking = func() {} //nolint:gochecknoglobals // the tests' seam, a no-op in a run

// heldFile is a slot JobPool gave: its go-files lock, which no child
// gets.
type heldFile struct {
	n int
	l *lock.Lock
	h spec.SlotHolder
}

// Number is the slot's number.
func (h *heldFile) Number() int { return h.n }

// Holder is what the slot says now.
func (h *heldFile) Holder() spec.SlotHolder { return h.h }

// Record writes holder as the slot's note, whole: a temp file renamed over
// the one before, so a Read beside it reads the old note or the new, never
// half of one.
func (h *heldFile) Record(holder spec.SlotHolder) error {
	if h.l == nil {
		return errors.New("no slot is held")
	}
	holder.Slot = h.n
	if err := h.l.Note(noted(holder)); err != nil {
		return err
	}
	h.h = holder
	return nil
}

// Release removes the slot's note and lets the slot go; a second does
// nothing.
func (h *heldFile) Release() error {
	if h.l == nil {
		return nil
	}
	err := h.l.Release()
	h.l = nil
	return err
}

// slotSet is dir's slots as go-files counts them: slot-N, locked, with
// its holder in slot-N.json.
func slotSet(root *os.Root, slots int) lock.Slots {
	each := make([]lock.Slot, slots)
	for n := range each {
		name := slotPrefix + strconv.Itoa(n)
		each[n] = lock.Slot{Name: name, Note: name + noteExt}
	}
	return lock.Slots{Root: root, Each: each}
}

// Acquire waits for a slot of s, in turn, until ctx ends.
func (JobPool) Acquire(ctx context.Context, s spec.SlotSpec) (spec.HeldSlot, error) {
	if s.Slots < 1 {
		return nil, fmt.Errorf("a job of %d slots runs nothing", s.Slots)
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, waitDir), 0o700); err != nil {
		return nil, err
	}
	spec.Mark("mkdir")
	root, err := os.OpenRoot(s.Dir)
	if err != nil {
		return nil, err
	}
	spec.Mark("open root")
	defer root.Close() //nolint:errcheck // each lock keeps a root of its own; this one only finds the files
	if h, err := grab(root, s, ""); h != nil || !errors.Is(err, errBusy) {
		return orNil(h, err)
	}
	spec.Mark("BUSY: queued")
	ticket, name, err := enqueue(ctx, root, s)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = ticket.Release()                          //nolint:errcheck // a ticket left unheld is a dead waiter's, which the next waiter clears
		_ = root.Remove(filepath.Join(waitDir, name)) //nolint:errcheck // as above
	}()
	if s.Waiting != nil {
		st, names, _ := readSlots(s.Dir, s.Slots) //nolint:errcheck // a waiter is told what could be read; its turn reads again
		s.Waiting(st.Holders, ahead(st, names, name))
	}
	t := time.NewTicker(cmp(s.Poll, slotPoll))
	defer t.Stop()
	for {
		h, err := grab(root, s, name)
		if h != nil || (err != nil && !errors.Is(err, errBusy)) {
			return orNil(h, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

// orNil keeps a nil *heldFile from becoming a non-nil HeldSlot.
func orNil(h *heldFile, err error) (spec.HeldSlot, error) {
	if h == nil {
		return nil, err
	}
	return h, err
}

func cmp(d, or time.Duration) time.Duration {
	if d <= 0 {
		return or
	}
	return d
}

// grab takes a free slot if it is this waiter's turn. With no ticket it is
// the first look: a slot is taken only when nobody waits.
func grab(root *os.Root, s spec.SlotSpec, ticket string) (*heldFile, error) {
	if err := turn(root, s, ticket); err != nil {
		return nil, err
	}
	spec.Mark("turn")
	locking()
	l, n, err := slotSet(root, s.Slots).Take()
	spec.Mark("lock")
	switch {
	case lock.IsHeld(err):
		return nil, errBusy
	case err != nil:
		return nil, err
	}
	// The turn read above may be stale by now: a waiter ahead of this
	// one may have queued between it and the lock, as an e2e behind
	// two builders does, and the slot is its.
	if err := turn(root, s, ticket); err != nil {
		return nil, errors.Join(err, l.Release())
	}
	spec.Mark("turn again")
	h := s.Holder
	h.Slot, h.Since = n, time.Now().UTC()
	if err := l.Note(noted(h)); err != nil {
		return nil, errors.Join(err, l.Release())
	}
	spec.Mark("note")
	return &heldFile{n: n, l: l, h: h}, nil
}

// turn is nil when it is ticket's turn for a slot of s, and errBusy while
// as many waiters as there are slots are ahead of it.
func turn(root *os.Root, s spec.SlotSpec, ticket string) error {
	rank, err := rankOf(root, ticket)
	if err != nil {
		return err
	}
	if rank >= s.Slots || (ticket == "" && rank > 0) {
		return errBusy // a first look never steps ahead of one waiting
	}
	return nil
}

// enqueue takes this waiter's ticket, a go-files lock in waiting/ named in
// turn, and writes its holder as the note beside it. Until the note is
// there no other waiter counts it or clears it.
func enqueue(ctx context.Context, root *os.Root, s spec.SlotSpec) (*lock.Lock, string, error) {
	h := s.Holder
	h.Slot, h.Since = -1, time.Now().UTC()
	name := ticketName(h.Priority, time.Now().UnixNano(), os.Getpid())
	soon, cancel := context.WithTimeout(ctx, ticketTake)
	defer cancel()
	l, err := lock.WaitIn(soon, root, filepath.Join(waitDir, name), filepath.Join(waitDir, name+noteExt))
	if err != nil {
		return nil, "", err
	}
	if err := l.Note(noted(h)); err != nil {
		return nil, "", errors.Join(err, l.Release(), root.Remove(filepath.Join(waitDir, name)))
	}
	return l, name, nil
}

// ticketName sorts in turn: the higher priority first, then the earlier.
// The random tail keeps two waiters of one process apart when the clock
// gives both the same instant, as it does on a Mac. It has no dot, so a
// note beside it and a note's temp file are never taken for a ticket.
func ticketName(prio int, at int64, pid int) string {
	prio = min(max(prio, -maxPrio), maxPrio)
	return fmt.Sprintf("%04d-%020d-%d-%s", maxPrio-prio, at, pid, rand.Text())
}

// rankOf is how many waiters are ahead of mine, "" for a first look
// (every waiter is ahead). A ticket nobody holds whose note is there
// belongs to a waiter that died, and is removed.
func rankOf(root *os.Root, mine string) (int, error) {
	names, err := tickets(root)
	if err != nil {
		return 0, err
	}
	rank := 0
	for _, n := range names {
		if n == mine {
			return rank, nil
		}
		if _, ok := waiter(root, n, true); ok {
			rank++
		}
	}
	return rank, nil
}

func tickets(root *os.Root) ([]string, error) {
	d, err := root.Open(waitDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer d.Close() //nolint:errcheck // read only: a failed close changes nothing that was read
	all, err := d.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range all {
		if !strings.Contains(n, ".") {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

// waiter is who holds the ticket name, and whether a waiter does: by
// go-files' probe, which holds nothing. A ticket held with its note not
// yet written, or one that can't be probed, is a waiter whose holder is
// unread, never skipped. An unheld ticket with no note is a waiter between
// its make and its lock, and an unheld one whose note is there a waiter
// that died, which sweep removes.
func waiter(root *os.Root, name string, sweep bool) (spec.SlotHolder, bool) {
	ticket, note := filepath.Join(waitDir, name), filepath.Join(waitDir, name+noteExt)
	unread := spec.SlotHolder{Slot: -1, Command: spec.SlotUnread}
	// The note is looked for before the probe: a waiter writes it only while
	// it holds the ticket, so a note seen first and a ticket unheld after
	// are a dead waiter's. Probing first would take a note written in
	// between for a dead one's and remove a live waiter's.
	_, noteErr := root.Lstat(note)
	_, held, err := lock.ProbeIn(root, ticket, note) //nolint:errcheck // the first value is the holder, an error type, read below by HolderIn
	switch {
	case err != nil:
		return unread, true
	case !held:
		if sweep && noteErr == nil {
			_ = root.Remove(note)   //nolint:errcheck // a dead waiter's note: the next look tries again
			_ = root.Remove(ticket) //nolint:errcheck // as above
		}
		return spec.SlotHolder{}, false
	}
	_, b, err := lock.HolderIn(root, note) //nolint:errcheck // the first value is the holder, an error type; the note is all a waiter says
	if err != nil || b == nil {
		return unread, true
	}
	h := parseHolder(b)
	h.Slot = -1
	return h, true
}

// ahead is who waits ahead of ticket, in turn: names are st.Waiting's
// ticket names, in step.
func ahead(st spec.SlotStatus, names []string, ticket string) []spec.SlotHolder {
	if i := slices.Index(names, ticket); i >= 0 {
		return st.Waiting[:i]
	}
	return st.Waiting
}

// Read is who holds each of dir's slots and who waits, in turn. It holds
// nothing and writes nothing: each slot and each ticket is probed, and a
// dead waiter's ticket is left for the next waiter to clear.
func (JobPool) Read(dir string, slots int) (spec.SlotStatus, error) {
	st, _, err := readSlots(dir, slots)
	return st, err
}

// readSlots is Read and each waiter's ticket name, in step.
func readSlots(dir string, slots int) (spec.SlotStatus, []string, error) {
	st := spec.SlotStatus{Holders: []spec.SlotHolder{}, Waiting: []spec.SlotHolder{}}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		st.Free = slots
		return st, nil, nil
	}
	if err != nil {
		return st, nil, err
	}
	defer root.Close() //nolint:errcheck // read only: a failed close changes nothing that was read
	probed, err := slotSet(root, slots).Probe()
	if err != nil {
		return st, nil, err
	}
	for n, p := range probed {
		if !p.Held {
			st.Free++
			continue
		}
		h := spec.SlotHolder{PID: p.Holder.By, Since: p.Holder.Since, Command: spec.SlotUnread}
		switch {
		case p.Note != nil:
			h = parseHolder(p.Note)
		default:
			h = older(root, n, h)
		}
		h.Slot = n
		st.Holders = append(st.Holders, h)
	}
	names, err := tickets(root)
	if err != nil {
		return st, nil, err
	}
	var kept []string
	for _, n := range names {
		if h, ok := waiter(root, n, false); ok {
			st.Waiting = append(st.Waiting, h)
			kept = append(kept, n)
		}
	}
	return st, kept, nil
}

// older is the holder an older skein job wrote into slot n's lock
// file itself, for one release: or, where there is none, unread as is.
func older(root *os.Root, n int, unread spec.SlotHolder) spec.SlotHolder {
	f, err := root.Open(slotPrefix + strconv.Itoa(n))
	if err != nil {
		return unread
	}
	defer f.Close() //nolint:errcheck // read only: a failed close changes nothing that was read
	b, err := io.ReadAll(io.LimitReader(f, maxOlder))
	var h spec.SlotHolder
	if err != nil || len(b) == 0 || json.Unmarshal(b, &h) != nil {
		return unread
	}
	return h
}

// parseHolder is the holder a slot or a ticket says, or one whose Command
// says it could not be read.
func parseHolder(b []byte) spec.SlotHolder {
	var h spec.SlotHolder
	if json.Unmarshal(b, &h) != nil {
		return spec.SlotHolder{Command: spec.SlotUnread}
	}
	return h
}
