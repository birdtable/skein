package edges

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/kernel/logx"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Src is the src of every event the Recorder appends.
const Src = "edges"

// The reason codes a failed call ends with when its error says nothing of
// its own (a RefusedError's or a Reasoned error's reason comes first).
const (
	ReasonTimeout  = "timeout"
	ReasonCanceled = "canceled"
	ReasonNotFound = "not_found"
	// ReasonNotSupported is a call the adapter answered with
	// spec.ErrNotSupported: not a failure of the outside world, but still
	// a call that did not do what was asked.
	ReasonNotSupported = "not_supported"
	ReasonPermission   = "permission"
	ReasonError        = "error"
)

// errNoRecord is a Recorder the wiring gave no Append.
var errNoRecord = errors.New("no record to write to")

// Sent is what crossed in one call, as the callee counted it: nil is not
// counted, never 0.
type Sent struct {
	In  *int64
	Out *int64
}

// A RefusedError is a call skein held back before it ran, and why: the
// Recorder writes it as refused, with Reason as its code.
type RefusedError struct {
	Reason string
}

func (e *RefusedError) Error() string { return "refused: " + e.Reason }

// Reasoned is an error that names its own reason code, such as auth.
type Reasoned interface {
	error
	Reason() string
}

// A Recorder records outside calls as edge events, written through Append,
// on the real clock. With no Append each event is refused, and logged.
type Recorder struct {
	// Project is the project the events are of; "" is the machine's.
	Project string
	// Append writes one event, which the program's wiring gives.
	Append func(spec.SpoolEvent) error
	// Now is the clock a call is timed on; nil is time.Now.
	Now func() time.Time
	Log *slog.Logger

	// Every, where it is above 0, makes the Recorder count a call that
	// returned ok within Slow in memory and append one sum event of each
	// kind and target every Every, and at Flush: the call's own event is
	// then only an error, a refusal or a slow call. 0 appends every call.
	Every time.Duration
	// Slow is the longest an ok call is only counted; 0 is a second.
	Slow time.Duration

	mu      sync.Mutex
	sums    map[sumKey]*sum
	flushed time.Time
	timer   *time.Timer

	flushing sync.Mutex // held while a Flush appends its sums

	// failing is whether the last append failed: a failure is logged once,
	// when its events stop being sent, and again only after they were.
	failing atomic.Bool
}

// Call runs fn, the call adapter's op makes to target, and appends one
// event of it. What fn returns is returned unchanged, and the result it
// sets travels in fn's own closure: the record never touches either. An
// event that cannot be appended is logged and dropped: recording fails open.
// target is redacted here, so a URL's query or a home path never reaches
// the record (redact.Target).
func (r *Recorder) Call(adapter, op, target string, fn func() (Sent, error)) error {
	e, err := r.run(adapter, op, target, fn)
	r.record(e)
	return err
}

// CallContext is Call for a port whose call takes a context. The event of a
// call its context ended is written all the same.
func (r *Recorder) CallContext(_ context.Context, adapter, op, target string, fn func() (Sent, error)) error {
	return r.Call(adapter, op, target, fn)
}

// run runs fn and is its edge, timed on r.Now, and what fn returned.
func (r *Recorder) run(adapter, op, target string, fn func() (Sent, error)) (spec.Edge, error) {
	now := r.Now
	if now == nil {
		now = time.Now
	}
	start := now()
	sent, err := fn()
	outcome, reason := Outcome(err)
	return spec.Edge{Adapter: adapter, Op: op, Target: redact.Target(target), Start: start.UTC(),
		Duration: now().Sub(start), BytesIn: sent.In, BytesOut: sent.Out, Outcome: outcome, Reason: reason}, err
}

// Outcome is how a call that returned err ended, and its reason code: ok
// for nil, refused for a RefusedError, and failed for anything else.
func Outcome(err error) (spec.Outcome, string) {
	if err == nil {
		return spec.OutcomeOK, ""
	}
	if re, ok := errors.AsType[*RefusedError](err); ok {
		return spec.OutcomeRefused, re.Reason
	}
	return spec.OutcomeFailed, reasonOf(err)
}

// timeout is an error that says whether it was a timeout, as a network
// error does.
type timeout interface {
	error
	Timeout() bool
}

// reasonOf is a failed call's reason code.
func reasonOf(err error) string {
	if r, ok := errors.AsType[Reasoned](err); ok && r.Reason() != "" {
		return r.Reason()
	}
	if t, ok := errors.AsType[timeout](err); ok && t.Timeout() {
		return ReasonTimeout
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return ReasonTimeout
	case errors.Is(err, context.Canceled):
		return ReasonCanceled
	case errors.Is(err, spec.ErrNotSupported):
		return ReasonNotSupported
	case errors.Is(err, fs.ErrNotExist):
		return ReasonNotFound
	case errors.Is(err, fs.ErrPermission):
		return ReasonPermission
	}
	return ReasonError
}

// record appends e, and logs a record that cannot be written once.
func (r *Recorder) record(e spec.Edge) {
	if r.Every > 0 && r.count(e) {
		return
	}
	r.logFailure(e, r.appendEdge(e))
}

// logFailure logs err, once until an event is appended again.
func (r *Recorder) logFailure(e spec.Edge, err error) {
	if err != nil {
		if !r.failing.Swap(true) {
			log := r.Log
			if log == nil {
				log = logx.Discard()
			}
			log.Warn("an outside call was not recorded: its event could not be sent",
				"kind", e.Kind(), "project", r.Project, "err", err)
		}
		return
	}
	r.failing.Store(false)
}

// appendEdge writes e as one event, its fields the event's data.
func (r *Recorder) appendEdge(e spec.Edge) error {
	ev, err := r.event(e)
	if err != nil {
		return err
	}
	return r.appendEvent(ev)
}

// appendEvent writes ev through Append.
func (r *Recorder) appendEvent(ev spec.SpoolEvent) error {
	if r.Append == nil {
		return errNoRecord
	}
	return r.Append(ev)
}

// event is e as the event r sends, its fields the event's data.
func (r *Recorder) event(e spec.Edge) (spec.SpoolEvent, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return spec.SpoolEvent{}, err
	}
	var data map[string]any
	if err := json.Unmarshal(b, &data); err != nil {
		return spec.SpoolEvent{}, err
	}
	return spec.SpoolEvent{TS: e.Start, Project: r.Project, Kind: e.Kind(), Src: Src, Data: data}, nil
}

// A sumKey is what the calls of one sum event share: a failed or refused
// call's outcome and reason too.
type sumKey struct {
	adapter, op, target string
	outcome             spec.Outcome
	reason              string
}

// A sum is the ok, fast calls of one sumKey since the last flush.
type sum struct {
	first time.Time
	n     int64
	total time.Duration
}

// DefaultSlow is how long an ok call may take and still only be counted.
const DefaultSlow = time.Second

// count adds e to its sum where it is a call within Slow, and is whether
// it did; an interval past Every since the last flush then appends the sums.
// A slow call is not counted, and neither is the first failed or refused
// call of a kind, target and reason since the last flush: each is its own
// event, written at once. The same failure again is counted in a sum of its
// own, so a call that fails every second is two rows a minute, not sixty.
func (r *Recorder) count(e spec.Edge) bool {
	slow := r.Slow
	if slow == 0 {
		slow = DefaultSlow
	}
	if e.Duration > slow {
		return false
	}
	now := r.Now
	if now == nil {
		now = time.Now
	}
	r.mu.Lock()
	if r.sums == nil {
		r.sums = map[sumKey]*sum{}
		r.flushed = now()
		// A process that stops calling still sends what it counted, within
		// Every: the count is not held until a next call or its exit.
		r.timer = time.AfterFunc(r.Every, r.Flush)
	}
	k := sumKey{e.Adapter, e.Op, e.Target, e.Outcome, e.Reason}
	s := r.sums[k]
	if s == nil && e.Outcome != spec.OutcomeOK {
		r.sums[k] = &sum{}
		r.mu.Unlock()
		return false
	}
	if s == nil {
		s = &sum{first: e.Start}
		r.sums[k] = s
	}
	if s.n == 0 {
		s.first = e.Start
	}
	s.n++
	s.total += e.Duration
	due := now().Sub(r.flushed) >= r.Every
	r.mu.Unlock()
	if due {
		r.Flush()
	}
	return true
}

// Flush appends one sum event for each kind, target, outcome and reason
// counted since the last flush: the kind of the calls, the fields of an edge with count, the
// calls it sums, and its duration their total. A sum that cannot be
// appended is logged and dropped, as an event is. It returns only after a
// flush already under way, the timer's, has appended its sums, so a program
// that sends its records after it sends those too.
func (r *Recorder) Flush() {
	r.flushing.Lock()
	defer r.flushing.Unlock()
	r.mu.Lock()
	sums := r.sums
	r.sums = nil
	r.flushed = time.Time{}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.mu.Unlock()
	for k, s := range sums {
		if s.n == 0 {
			continue // a failure written as its own event, and none again
		}
		e := spec.Edge{Adapter: k.adapter, Op: k.op, Target: k.target, Start: s.first.UTC(), Duration: s.total, Outcome: k.outcome, Reason: k.reason}
		ev, err := r.event(e)
		if err == nil {
			ev.Data["count"] = s.n
			err = r.appendEvent(ev)
		}
		r.logFailure(e, err)
	}
}
