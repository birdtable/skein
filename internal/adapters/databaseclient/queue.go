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

// A Queue is the writes of one database in the order they came, each sent
// until the database answers it, so that after a break the unconfirmed ones go
// first. A message that writes nothing goes straight through.
type Queue struct {
	send    Send
	most    int
	added   chan struct{}
	stopped chan struct{}
	refused func(SetAside)

	mu      sync.Mutex
	waiting []*queued
	aside   []SetAside
}

// NewQueue is a queue over send that holds at most most writes. Run sends them.
func NewQueue(send Send, most int) *Queue {
	return &Queue{send: send, most: most, added: make(chan struct{}, 1), stopped: make(chan struct{})}
}

// OnRefused has refused told of each write as it is set aside, so that it can
// be shown outside this process. It is set before Run.
func (q *Queue) OnRefused(refused func(SetAside)) { q.refused = refused }

// Send is the Send of a Client. A write is answered once the database has
// answered it; one whose caller stops waiting stays in the queue and is still
// sent.
func (q *Queue) Send(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
	if !slices.Contains(spec.DatabaseWrites(), m.Name) {
		return q.send(ctx, m)
	}
	w := &queued{m: m, done: make(chan struct{})}
	q.mu.Lock()
	if len(q.waiting) >= q.most {
		q.mu.Unlock()
		return spec.DatabaseAnswer{}, fmt.Errorf("%w: %d", ErrQueueFull, q.most)
	}
	q.waiting = append(q.waiting, w)
	q.mu.Unlock()
	select {
	case q.added <- struct{}{}:
	default: // Run already has word
	}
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
	wait := retryFirst
	for ctx.Err() == nil {
		w := q.first()
		if w == nil {
			select {
			case <-q.added:
			case <-ctx.Done():
			}
			continue
		}
		a, err := q.send(ctx, w.m)
		if err != nil {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
			}
			wait = min(2*wait, retryMost)
			continue
		}
		wait = retryFirst
		q.answered(w, a)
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
	if s, is := q.settle(w, a); is && q.refused != nil {
		q.refused(s)
	}
}

// settle takes w off the queue with its answer, and is what it set aside.
func (q *Queue) settle(w *queued, a spec.DatabaseAnswer) (s SetAside, is bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting = slices.Delete(q.waiting, 0, 1)
	if a.Refused != nil && (a.Refused.Bound == nil || w.left) {
		s, is = SetAside{Message: w.m, Why: a.Refused.Text}, true
		q.aside = append(q.aside, s)
		q.aside = q.aside[max(0, len(q.aside)-setAsideKept):]
	}
	w.a = a
	close(w.done)
	return s, is
}
