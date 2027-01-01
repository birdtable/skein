package databaseclient

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// errStopped is a write whose queue has stopped sending.
var errStopped = errors.New("the queue of writes has stopped")

const (
	// retryFirst and retryMost are the waits between two tries of a database
	// that is not reached: it doubles from the first to the most.
	retryFirst = 100 * time.Millisecond
	retryMost  = 2 * time.Second
	// retryTries is how many failures in a row end the quick tries: from then
	// on one is made at each event, and after retryLate without one.
	retryTries = 5
	retryLate  = time.Minute
	// setAsideKept is how many refused writes are kept to be shown, the newest.
	setAsideKept = 100
	// endWithin is how long a lane has to return once its queue's ctx ended,
	// which ends the send it waits for.
	endWithin = 2 * time.Second
)

// A SetAside is a write the database refused, or one whose sending panicked:
// it is not sent again. A start refused for the binding in its way is none
// while its caller waits, who decides it again.
type SetAside struct {
	Message spec.DatabaseMessage
	Why     string
}

type queued struct {
	m    spec.DatabaseMessage
	l    *lane
	a    spec.DatabaseAnswer
	done chan struct{} // closed once a is the database's answer
	left bool          // its caller stopped waiting
}

// A lane is the writes of a queue that wait for one another: one is sent once
// the one before it is answered. No write waits for another lane's.
type lane struct {
	holds string // what its writes are called in what is said of them
	added chan struct{}
	down  chan struct{} // closed, and made anew, by each try after the tries stopped
	why   error         // what that try failed on
	now   *queued       // the write last taken to be sent; the queue's mu guards it
}

func newLane(holds string) *lane {
	return &lane{holds: holds, added: make(chan struct{}, 1), down: make(chan struct{})}
}

// A Queue is the writes of one database in the order they came, each kept
// until the database answers it, so that after a break the unconfirmed ones go
// first. A message that writes nothing goes straight through.
//
// The order is that of the requests, which are all writes but two: the facts
// of transcripts (PutFacts) and the events taken in from their files
// (PutEventLater). The database writes those below every request, a round of
// facts for seconds, and nothing that is answered depends on them, so each of
// the two has a lane of its own and no request waits behind it.
//
// After retryTries failures in a row a lane says why and tries only at the
// next event, a message handed to Send, or once retryLate has passed; a caller
// still waiting is told why. A lane that holds no write keeps no timer.
//
// Each write goes to the copy of the database that was known when it was
// made. Once an answer names another, a restore has replaced it: everything
// Send is handed fails with spec.ErrDatabaseReplaced, and nothing is sent,
// until Reopen.
type Queue struct {
	// Say, where set before Run, is told once why the tries stopped, and once
	// that the database answers again, by each lane for its own writes and
	// beside the others.
	Say func(format string, args ...any)
	// OnReplaced, where set before Run, is called on a goroutine of Run's when
	// an answer first names another copy of the database. It has what was read
	// of the database let go, and then calls Reopen. With none, or where it
	// panics, which is said, the queue stays closed.
	OnReplaced func()

	send     Send
	most     int
	requests *lane
	facts    *lane
	takenIn  *lane
	restored chan struct{} // an answer first named another copy
	stopped  chan struct{}
	refused  func(SetAside)

	mu      sync.Mutex
	waiting []*queued
	aside   []SetAside
	known   string // the copy of the database its writes are made for, "" before the first answer
	other   string // the copy an answer named since, "" while there is none
}

// NewQueue is a queue over send that holds at most most writes. Run sends them.
func NewQueue(send Send, most int) *Queue {
	return &Queue{send: send, most: most, restored: make(chan struct{}, 1), stopped: make(chan struct{}),
		requests: newLane("writes"), facts: newLane("writes of transcripts' facts"), takenIn: newLane("writes of events kept in files")}
}

func (q *Queue) lanes() []*lane { return []*lane{q.requests, q.facts, q.takenIn} }

// laneOf is the lane of the write name.
func (q *Queue) laneOf(name string) *lane {
	switch name {
	case "PutFacts":
		return q.facts
	case "PutEventLater":
		return q.takenIn
	}
	return q.requests
}

// OnRefused has refused told of each write as it is set aside, so that it can
// be shown outside this process. It is set before Run.
func (q *Queue) OnRefused(refused func(SetAside)) { q.refused = refused }

// Send is the Send of a Client. A write is answered once the database has
// answered it; one whose caller stops waiting stays in the queue and is still
// sent, but for one kept elsewhere (spec.KeptElsewhere), which leaves with its
// caller. A full queue takes no write but the deny of an allow it took, so it
// holds at most twice its most.
func (q *Queue) Send(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
	if !slices.Contains(spec.DatabaseWrites(), m.Name) {
		defer q.wake()
		return q.read(ctx, m)
	}
	w := &queued{m: m, l: q.laneOf(m.Name), done: make(chan struct{})}
	q.mu.Lock()
	if q.other != "" {
		q.mu.Unlock()
		return replaced(), nil
	}
	w.m.Copy = q.known
	if len(q.waiting) >= q.most && m.Name != "DenyDecision" {
		q.mu.Unlock()
		q.wake()
		return spec.DatabaseAnswer{}, fmt.Errorf("%w: %d", spec.ErrQueueFull, q.most)
	}
	q.waiting = append(q.waiting, w)
	down := w.l.down
	q.mu.Unlock()
	q.wake()
	select {
	case <-w.done:
		return w.a, nil
	case <-ctx.Done():
		if q.leave(ctx, w) {
			return w.a, nil
		}
		return spec.DatabaseAnswer{}, fmt.Errorf("%w: %s", ctx.Err(), after(ctx))
	case <-q.stopped:
		return spec.DatabaseAnswer{}, errStopped
	case <-down:
		if q.leave(ctx, w) {
			return w.a, nil
		}
		return spec.DatabaseAnswer{}, fmt.Errorf("%s: %w", after(ctx), q.unreached(w.l))
	}
}

// after says what comes of a write once its caller, whose ctx is ctx, leaves.
func after(ctx context.Context) string {
	if spec.KeptElsewhere(ctx) {
		return "it is kept, and sent when it is asked for again"
	}
	return "it is queued and will be sent"
}

// read is Send of a message that writes nothing. What a copy that is known no
// more answered is not handed on.
func (q *Queue) read(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
	q.mu.Lock()
	m.Copy = q.known
	q.mu.Unlock()
	a, err := q.send(ctx, m)
	if err != nil || q.heard(m.Copy, a.Copy) {
		return a, err
	}
	return replaced(), nil
}

// replaced is the answer to what was meant for a replaced copy.
func replaced() spec.DatabaseAnswer {
	return spec.DatabaseAnswer{Refused: spec.RefusalOf(spec.ErrDatabaseReplaced)}
}

// heard takes in that the copy named answered a message sent while sent was
// known, and reports whether that answer holds: it is the known copy's, and no
// other has answered.
func (q *Queue) heard(sent, named string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	switch {
	case named == "" || q.known == "":
		q.known = cmp.Or(named, q.known)
		return true
	case named == q.known:
		return q.other == ""
	case named == sent: // answered before the restore, and read after Reopen
		return false
	}
	if q.other == "" {
		select {
		case q.restored <- struct{}{}:
		default: // the word of the restore before it is not taken yet
		}
	}
	q.other = named
	return false
}

// letGo calls OnReplaced after each restore, until ctx ends. Each call is a
// step, so a panic in it ends no process.
func (q *Queue) letGo(ctx context.Context) {
	for {
		select {
		case <-q.restored:
		case <-ctx.Done():
			return
		}
		if q.OnReplaced == nil {
			continue
		}
		if err := step.Run(ctx, step.Limits{}, func(context.Context) error { q.OnReplaced(); return nil }); err != nil && ctx.Err() == nil {
			q.say("the database was restored, and nothing is read of it or written to it: what was read before could not be let go: %v", err)
		}
	}
}

// Reopen is called once nothing read of a replaced copy is held any more: the
// writes made for it that it has not confirmed are set aside and never sent
// again, since what they were decided on is gone, and the queue goes on with
// the copy that answered. It does nothing where no other copy has.
func (q *Queue) Reopen() {
	q.mu.Lock()
	if q.other == "" {
		q.mu.Unlock()
		return
	}
	q.known, q.other = q.other, ""
	waited := q.waiting
	q.waiting = nil
	aside := make([]SetAside, 0, len(waited))
	for _, w := range waited {
		w.a = replaced()
		aside = append(aside, SetAside{Message: w.m, Why: w.a.Refused.Text})
		q.keep(aside[len(aside)-1])
		close(w.done)
	}
	q.mu.Unlock()
	if q.refused != nil {
		for _, s := range aside {
			q.refused(s)
		}
	}
	if len(waited) > 0 {
		q.say("the database was restored: %d writes made before it was read again are set aside, not stored in it", len(waited))
	}
	q.wake()
}

// keep adds s to the refused writes; mu is held.
func (q *Queue) keep(s SetAside) {
	q.aside = append(q.aside, s)
	q.aside = q.aside[max(0, len(q.aside)-setAsideKept):]
}

// giveUp tells the callers that wait in l what the last try failed on.
func (q *Queue) giveUp(l *lane, why error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	l.why = why
	close(l.down)
	l.down = make(chan struct{})
}

func (q *Queue) unreached(l *lane) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return l.why
}

// wake is an event: a lane that stopped trying tries once more.
func (q *Queue) wake() {
	for _, l := range q.lanes() {
		select {
		case l.added <- struct{}{}:
		default: // Run already has word
		}
	}
}

// leave marks w as one whose caller no longer waits, unless it is answered,
// which it reports. One kept elsewhere is taken out: a try of it under way may
// still store it, and then storing it again changes nothing.
func (q *Queue) leave(ctx context.Context, w *queued) (answered bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	select {
	case <-w.done:
		return true
	default:
		w.left = true
		if spec.KeptElsewhere(ctx) {
			q.waiting = slices.DeleteFunc(q.waiting, func(other *queued) bool { return other == w })
		}
		return false
	}
}

// Run sends the queued writes, one at a time in each lane, until ctx ends. It
// is called once.
//
// Each lane's sending is a step, so a panic in it ends neither the process nor
// another lane. It is said, the write that was being sent is set aside and its
// caller told, and the lane goes on with the next (fell).
func (q *Queue) Run(ctx context.Context) {
	defer close(q.stopped)
	step.Go(ctx, func() { q.letGo(ctx) })
	var sending sync.WaitGroup
	for _, l := range q.lanes() {
		sending.Go(func() {
			var why error
			for ctx.Err() == nil {
				before := why
				why = step.Run(ctx, step.Limits{Grace: endWithin}, func(ctx context.Context) error {
					if before != nil {
						q.fell(ctx, l, before)
					}
					q.run(ctx, l)
					return nil
				})
			}
		})
	}
	sending.Wait()
}

// fell sets aside the write l was sending when its sending ended on why, a
// panic, unless it was answered before that, and says so. The write may be
// stored all the same. It is not sent again: what panicked on it would again,
// and every write behind it would wait for ever.
func (q *Queue) fell(ctx context.Context, l *lane, why error) {
	select {
	case <-time.After(retryFirst): // one that panics each time keeps no core busy
	case <-ctx.Done():
	}
	q.mu.Lock()
	w := l.now
	l.now = nil
	i := slices.Index(q.waiting, w)
	var s SetAside
	if i >= 0 {
		w.a = spec.DatabaseAnswer{Refused: spec.RefusalOf(fmt.Errorf("sending it failed inside skein, so it is set aside: %w", why))}
		s = SetAside{Message: w.m, Why: w.a.Refused.Text}
		q.waiting = slices.Delete(q.waiting, i, i+1)
		q.keep(s)
		close(w.done)
	}
	q.mu.Unlock()
	if i >= 0 && q.refused != nil {
		q.refused(s)
	}
	var stack []byte
	if p, is := errors.AsType[*step.Panic](why); is {
		stack = p.Stack
	}
	q.say("sending the %s %v, and goes on with the next of them\n%s", l.holds, why, stack)
}

// run is Run for the writes of l.
func (q *Queue) run(ctx context.Context, l *lane) {
	wait, failed := retryFirst, 0
	for ctx.Err() == nil {
		w, m := q.first(l)
		if w == nil {
			l.event(ctx)
			continue
		}
		select {
		case <-l.added: // an event before this try is not the next one
		default:
		}
		a, err := q.send(ctx, m)
		switch {
		case err == nil:
			if failed >= retryTries {
				q.say("skein-database answers the %s again", l.holds)
			}
			wait, failed = retryFirst, 0
			q.answered(w, m.Copy, a)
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
				q.say("skein-database did not answer %d times in a row, so %d %s wait and are tried again each minute: %v", failed, q.held(l), l.holds, err)
			}
			q.giveUp(l, err)
			late, cancel := context.WithTimeout(ctx, retryLate)
			l.event(late)
			cancel()
		}
	}
}

// event waits for the next one, or for ctx to end.
func (l *lane) event(ctx context.Context) {
	select {
	case <-l.added:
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

// held is how many of them are l's.
func (q *Queue) held(l *lane) (n int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, w := range q.waiting {
		if w.l == l {
			n++
		}
	}
	return n
}

// SetAside is the writes the database refused, the oldest first.
func (q *Queue) SetAside() []SetAside {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.aside)
}

// first is the write of l to send now and its message, nil for none: none is
// sent while another copy than the known one answers.
func (q *Queue) first(l *lane) (*queued, spec.DatabaseMessage) {
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.IndexFunc(q.waiting, func(w *queued) bool { return w.l == l })
	if i < 0 || q.other != "" {
		return nil, spec.DatabaseMessage{}
	}
	l.now = q.waiting[i]
	return l.now, l.now.m
}

// answered takes w out of the queue with a, the answer to it as sent for the
// copy sent. A write refused for its copy stays, for Reopen to set aside; one
// made before any copy was known is sent again for the one that refused it,
// which stored nothing.
func (q *Queue) answered(w *queued, sent string, a spec.DatabaseAnswer) {
	if s, is := q.settle(w, sent, a); is && q.refused != nil {
		q.refused(s)
	}
}

// settle is answered's change to the queue, and what it set aside.
func (q *Queue) settle(w *queued, sent string, a spec.DatabaseAnswer) (s SetAside, is bool) {
	if a.Refused != nil && errors.Is(a.Refused, spec.ErrDatabaseReplaced) && a.Copy != "" && a.Copy != sent {
		q.heard(sent, a.Copy)
		q.mu.Lock()
		defer q.mu.Unlock()
		if sent == "" {
			w.m.Copy = q.known
		}
		return s, false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	i := slices.Index(q.waiting, w)
	if i < 0 { // Reopen has set it aside, or it left with its caller
		return s, false
	}
	q.waiting = slices.Delete(q.waiting, i, i+1)
	if a.Refused != nil && (a.Refused.Bound == nil || w.left) {
		s, is = SetAside{Message: w.m, Why: a.Refused.Text}, true
		q.keep(s)
	}
	w.a = a
	close(w.done)
	return s, is
}
