package databaseclient

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrQueueFull is a write not taken: as many wait as the queue holds.
var ErrQueueFull = errors.New("too many writes wait for skein-database")

// errStopped is a write whose queue has stopped sending.
var errStopped = errors.New("the queue of writes has stopped")

const (
	// retryFirst and retryMost are the waits between two tries of a database
	// that is not reached: it doubles from the first to the most.
	retryFirst = 100 * time.Millisecond
	retryMost  = 2 * time.Second
	// retryTries is how many failures in a row end the tries until the next
	// event.
	retryTries = 5
	// setAsideKept is how many refused writes are kept to be shown, the newest.
	setAsideKept = 100
)

// A SetAside is a write the database refused: it is not sent again. A
// start refused for the binding in its way is none while its caller waits,
// who decides it again.
type SetAside struct {
	Message spec.DatabaseMessage
	Why     string
}

type queued struct {
	m    spec.DatabaseMessage
	a    spec.DatabaseAnswer
	done chan struct{} // closed once a is the database's answer
	left bool          // its caller stopped waiting
}

// A Queue is the writes of one database in the order they came, each kept
// until the database answers it, so that after a break the unconfirmed ones go
// first. A message that writes nothing goes straight through. After
// retryTries failures in a row it says why and stops trying until the next
// event, a message handed to Send; a caller still waiting is told why.
type Queue struct {
	// Say, where set before Run, is told once why the tries stopped, and once
	// that the database answers again.
	Say func(format string, args ...any)

	send    Send
	most    int
	added   chan struct{}
	stopped chan struct{}

	mu      sync.Mutex
	waiting []*queued
	aside   []SetAside
	down    chan struct{} // closed, and made anew, by each try after the tries stopped
	why     error         // what that try failed on
}

// NewQueue is a queue over send that holds at most most writes. Run sends them.
func NewQueue(send Send, most int) *Queue {
	return &Queue{send: send, most: most, added: make(chan struct{}, 1), stopped: make(chan struct{}), down: make(chan struct{})}
}

// Send is the Send of a Client. A write is answered once the database has
// answered it; one whose caller stops waiting stays in the queue and is still
// sent.
func (q *Queue) Send(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
	if !slices.Contains(spec.DatabaseWrites(), m.Name) {
		defer q.wake()
		return q.send(ctx, m)
	}
	w := &queued{m: m, done: make(chan struct{})}
	q.mu.Lock()
	if len(q.waiting) >= q.most {
		q.mu.Unlock()
		q.wake()
		return spec.DatabaseAnswer{}, fmt.Errorf("%w: %d", ErrQueueFull, q.most)
	}
	q.waiting = append(q.waiting, w)
	down := q.down
	q.mu.Unlock()
	q.wake()
	select {
	case <-w.done:
		return w.a, nil
	case <-ctx.Done():
		if q.leave(w) {
			return w.a, nil
		}
		return spec.DatabaseAnswer{}, fmt.Errorf("%w: it is queued and will be sent", ctx.Err())
	case <-q.stopped:
		return spec.DatabaseAnswer{}, errStopped
	case <-down:
		if q.leave(w) {
			return w.a, nil
		}
		return spec.DatabaseAnswer{}, fmt.Errorf("it is queued and will be sent: %w", q.unreached())
	}
}

// giveUp tells the callers that wait what the last try failed on.
func (q *Queue) giveUp(why error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.why = why
	close(q.down)
	q.down = make(chan struct{})
}

func (q *Queue) unreached() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.why
}

// wake is an event: a queue that stopped trying tries once more.
func (q *Queue) wake() {
	select {
	case q.added <- struct{}{}:
	default: // Run already has word
	}
}

// leave marks w as one whose caller no longer waits, unless it is answered,
// which it reports.
func (q *Queue) leave(w *queued) (answered bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	select {
	case <-w.done:
		return true
	default:
		w.left = true
		return false
	}
}

// Run sends the queued writes, one at a time, until ctx ends. It is called
// once.
func (q *Queue) Run(ctx context.Context) {
	defer close(q.stopped)
	wait, failed := retryFirst, 0
	for ctx.Err() == nil {
		w := q.first()
		if w == nil {
			q.event(ctx)
			continue
		}
		select {
		case <-q.added: // an event before this try is not the next one
		default:
		}
		a, err := q.send(ctx, w.m)
		switch {
		case err == nil:
			if failed >= retryTries {
				q.say("skein-database answers again")
			}
			wait, failed = retryFirst, 0
			q.answered(w, a)
		case ctx.Err() != nil:
		default:
			if failed++; failed < retryTries {
				select {
				case <-time.After(wait):
				case <-ctx.Done():
				}
				wait = min(2*wait, retryMost)
				continue
			}
			if failed == retryTries {
				q.say("skein-database did not answer %d times in a row, so %d writes wait for the next event: %v", failed, q.Waiting(), err)
			}
			q.giveUp(err)
			q.event(ctx)
		}
	}
}

// event waits for the next one, or for ctx to end.
func (q *Queue) event(ctx context.Context) {
	select {
	case <-q.added:
	case <-ctx.Done():
	}
}

func (q *Queue) say(format string, args ...any) {
	if q.Say != nil {
		q.Say(format, args...)
	}
}

// Waiting is how many writes the database has not answered.
func (q *Queue) Waiting() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.waiting)
}

// SetAside is the writes the database refused, the oldest first.
func (q *Queue) SetAside() []SetAside {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.aside)
}

func (q *Queue) first() *queued {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.waiting) == 0 {
		return nil
	}
	return q.waiting[0]
}

func (q *Queue) answered(w *queued, a spec.DatabaseAnswer) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting = slices.Delete(q.waiting, 0, 1)
	if a.Refused != nil && (a.Refused.Bound == nil || w.left) {
		q.aside = append(q.aside, SetAside{Message: w.m, Why: a.Refused.Text})
		q.aside = q.aside[max(0, len(q.aside)-setAsideKept):]
	}
	w.a = a
	close(w.done)
}
