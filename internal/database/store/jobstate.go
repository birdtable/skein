//go:build cgo

package store

import (
	"strconv"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A lane is one of a Writer's two queues as the Engine says it: what waits
// in it and since when, and what it is committing now and how long its last
// transaction took.
type lane struct {
	name string
	mu   sync.Mutex
	next uint64
	// waiting is each write queued and not yet taken into a transaction, oldest first.
	waiting []waiter
	// busy is when the transaction now being committed began, zero while none is,
	// and with is how many writes it holds.
	busy time.Time
	with int
	last time.Duration
	ran  bool
}

type waiter struct {
	id uint64
	at time.Time
}

// enter notes a write queued and is its id.
func (l *lane) enter(now time.Time) uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.next++
	l.waiting = append(l.waiting, waiter{id: l.next, at: now})
	return l.next
}

// leave takes the write id out where it was not taken into a transaction.
func (l *lane) leave(id uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, w := range l.waiting {
		if w.id == id {
			l.waiting = append(l.waiting[:i], l.waiting[i+1:]...)
			return
		}
	}
}

// begin notes the transaction of batch begun at now.
func (l *lane) begin(batch []job, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, j := range batch {
		for i, w := range l.waiting {
			if w.id == j.id {
				l.waiting = append(l.waiting[:i], l.waiting[i+1:]...)
				break
			}
		}
	}
	l.busy, l.with = now, len(batch)
}

// end notes the transaction done at now.
func (l *lane) end(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last, l.ran = now.Sub(l.busy), true
	l.busy, l.with = time.Time{}, 0
}

// state is the lane as a spec.JobState read at now.
func (l *lane) state(now time.Time) spec.JobState {
	l.mu.Lock()
	defer l.mu.Unlock()
	n, longest := len(l.waiting), time.Duration(0)
	if n > 0 {
		longest = now.Sub(l.waiting[0].at)
	}
	s := spec.JobState{Name: l.name, Waiting: &n, LongestWait: &longest}
	if !l.busy.IsZero() {
		since := l.busy
		s.BusySince = &since
		s.BusyWith = strconv.Itoa(l.with) + " writes in one transaction"
		if l.with == 1 {
			s.BusyWith = "1 write"
		}
	}
	if l.ran {
		last := l.last
		s.LastUnit = &last
	}
	return s
}

// Jobs is the writer's two lanes as the Engine says them: "writer", the
// requests' transactions, and "intake", the history taken in, the sweep and
// a compaction's two ends (all in the lane below the requests), each read
// now; and once a compaction has run or runs, "compaction": what the one
// under way is doing and since when, and when the last one ended and what
// it took.
func (w *Writer) Jobs() []spec.JobState {
	now := time.Now()
	out := []spec.JobState{w.requests.state(now), w.below.state(now)}
	if c, ok := w.compactions.state(); ok {
		out = append(out, c)
	}
	return out
}
