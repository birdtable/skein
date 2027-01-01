package main

// A fleet's bindings, as held. Every turn's start and end writes one, so
// dropping the list at each write would have the whole of it read as often.
// The row of a PutBinding of the Engine's own is put into the list instead,
// once skein-database says it is committed: by the write's answer or by the
// move of its stream, whichever comes first. The move names the write that
// made it, and one that is not such a PutBinding drops the list, as every
// other write of a binding does. The Engine's writes of one database go one
// at a time, but for the facts and the events taken in, which move no binding,
// so at most one row waits.

import (
	"cmp"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// putBinding is the write whose row is put into the held list.
const putBinding = "PutBinding"

// putsKept is how many of the latest writes put are remembered, so their moves,
// which can come well after their answers, drop nothing.
const putsKept = 64

// heldBindings is the fleets' bindings, each list ordered by agent.
type heldBindings struct {
	heldRows[spec.Binding]
	run string // the writes' of this database's client, set before any is made

	under *bindingUnder // the PutBinding under way, nil for none; mu guards it
	put   []uint64      // the numbers of the writes put, the newest last; mu guards it
}

// A bindingUnder is a PutBinding under way: its message's number, and its row
// as a read of the database would give it.
type bindingUnder struct {
	number uint64
	row    spec.Binding
}

// sending keeps the row of m, the write that is about to be sent; any other
// message leaves none waiting.
func (h *heldBindings) sending(m spec.DatabaseMessage) {
	var u *bindingUnder
	var b spec.Binding
	if m.Name == putBinding && len(m.Args) == 1 && spec.ReadDatabaseValue(m.Args[0], &b) == nil {
		// as the store keeps and reads it: to the microsecond, in UTC
		b.Schema, b.At = 2, b.At.UTC().Truncate(time.Microsecond)
		u = &bindingUnder{number: m.Number, row: b}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.under = u
}

// answered puts the row of the PutBinding under way, and is whether it did:
// a refusal and a lost answer leave none to put.
func (h *heldBindings) answered(write string, a spec.DatabaseAnswer) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	u := h.under
	h.under = nil
	if write != putBinding || a.Refused != nil || u == nil {
		return false
	}
	h.putLocked(u)
	return true
}

// moved takes what the stream says of a commit that moved the bindings: the
// list stays where a PutBinding of the Engine's own made it, and is else read
// again.
func (h *heldBindings) moved(m spec.Moved) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch own := h.run != "" && m.By.Run == h.run; {
	case own && h.under != nil && h.under.number == m.By.Number:
		h.putLocked(h.under)
		return
	case own && slices.Contains(h.put, m.By.Number):
		return
	case !own:
		h.under = nil // what another wrote is not to be written over
	}
	h.dropLocked()
}

// putLocked puts u's row into its fleet's list, where one is held. The list is
// every reader's, so it is made anew. A read under way is not held: it may not
// have the row.
func (h *heldBindings) putLocked(u *bindingUnder) {
	h.drops++
	if !slices.Contains(h.put, u.number) {
		h.put = append(h.put, u.number)
		h.put = h.put[max(0, len(h.put)-putsKept):]
	}
	rows, ok := h.rows[u.row.Project]
	if !ok {
		return
	}
	row := u.row
	if row.PID != nil {
		row.PID = new(*row.PID)
	}
	i, found := slices.BinarySearchFunc(rows, row.Agent, func(b spec.Binding, agent string) int { return cmp.Compare(b.Agent, agent) })
	next := slices.Clone(rows)
	if found {
		next[i] = row
	} else {
		next = slices.Insert(next, i, row)
	}
	h.rows[u.row.Project] = next
}
