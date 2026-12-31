package hosting

// The machine's job slots as rows: what was read of the slots' files made
// into one row a queue, one a holder and one a waiter.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SlotRows are machine's job slot rows as queues says them now, sorted by
// holder, over last, the rows as they were: a queue read again keeps since
// when it was read, and one that can't be read says why, its holders and
// waiters left as last read, never none (R5). A queue not among queues has no
// row; unread, when not "", is why no queue could be told, so each of last's
// is left and says so.
func SlotRows(machine string, queues []spec.SlotQueue, unread string, last []spec.RoomHolding, now time.Time) []spec.RoomHolding {
	was := map[string]spec.RoomHolding{}
	for _, h := range last {
		was[h.Holder] = h
		if unread != "" && h.OfQueue() {
			queues = append(queues, spec.SlotQueue{Name: h.Holder, Slots: int(h.Amount), Unread: unread})
		}
	}
	var out []spec.RoomHolding
	for _, q := range queues {
		out = append(out, queueRow(machine, q, was[q.Name], now))
		if q.Unread != "" {
			for _, h := range last {
				if h.Slot.Queue == q.Name && !h.OfQueue() {
					out = append(out, h)
				}
			}
			continue
		}
		out = append(out, jobRows(machine, q, was, now)...)
	}
	slices.SortFunc(out, func(a, b spec.RoomHolding) int { return strings.Compare(a.Holder, b.Holder) })
	return out
}

// queueRow is q's own row over had, the one it has.
func queueRow(machine string, q spec.SlotQueue, had spec.RoomHolding, now time.Time) spec.RoomHolding {
	h := spec.RoomHolding{Machine: machine, Resource: spec.RoomJobSlot, Holder: q.Name, Amount: int64(q.Slots), Since: now,
		Slot: spec.RoomSlot{Queue: q.Name, Number: spec.SlotWaits, Unread: q.Unread}}
	if had.OfQueue() && had.Amount == h.Amount && had.Slot.Unread == q.Unread {
		h.Since = had.Since
	}
	if q.Unread == "" {
		if h.Slot.ReadSince = had.Slot.ReadSince; h.Slot.ReadSince.IsZero() {
			h.Slot.ReadSince = now
		}
	}
	return h
}

// jobRows are the rows of q's holders and waiters over was, the rows as they
// were by holder; one whose file says no time keeps its row's, or began now.
func jobRows(machine string, q spec.SlotQueue, was map[string]spec.RoomHolding, now time.Time) []spec.RoomHolding {
	out := make([]spec.RoomHolding, 0, len(q.Status.Holders)+len(q.Status.Waiting))
	row := func(holder string, amount int64, h spec.SlotHolder) {
		since := h.Since
		if since.IsZero() {
			if since = was[holder].Since; since.IsZero() {
				since = now
			}
		}
		out = append(out, spec.RoomHolding{Machine: machine, Resource: spec.RoomJobSlot, Holder: holder, Project: h.Project, Amount: amount, Since: since,
			Slot: spec.RoomSlot{Queue: q.Name, Number: h.Slot, Job: h.Job, Agent: h.Agent, Kind: h.Kind, Priority: h.Priority,
				PID: h.PID, Command: h.Command}})
	}
	for _, h := range q.Status.Holders {
		row(fmt.Sprintf("%s/%d", q.Name, h.Slot), 1, h)
	}
	waits := map[int]int{}
	for _, h := range q.Status.Waiting {
		h.Slot = spec.SlotWaits
		holder := fmt.Sprintf("%s/waiting/%d", q.Name, h.PID)
		if waits[h.PID]++; waits[h.PID] > 1 {
			holder = fmt.Sprintf("%s/%d", holder, waits[h.PID])
		}
		row(holder, 0, h)
	}
	return out
}
