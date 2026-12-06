package edges

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/logx"
	"github.com/birdtable/skein/internal/kernel/paths"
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

// A Recorder records outside calls as edge events. Given Dirs, it appends
// to the machine scope's spool under them on the real clock and logs
// nothing; with no Dirs and no Append each event is refused, and logged.
type Recorder struct {
	// Project is the spool the events go to; "" is the machine scope's.
	Project string
	// Dirs is skein's folders, whose state folder holds the spool, read once
	// where the run is wired (#3455).
	Dirs paths.Dirs
	// Append writes one event; nil is spool.Append under Dirs, or
	// spool.AppendMachine for the machine scope.
	Append func(spool.Event) error
	// Now is the clock a call is timed on; nil is time.Now.
	Now func() time.Time
	Log *slog.Logger

	// failing is whether the last append failed: a failure is logged once,
	// when the spool stops being written, and again only after it was.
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
	r.record(e, r.appendEdge)
	return err
}

// CallContext is Call for a port whose call takes ctx, which the event's
// append is made under: its values reach the spool, and its end does not
// drop the event of a call it ended (#3539). The ports with no ctx of
// their own stay on Call.
func (r *Recorder) CallContext(ctx context.Context, adapter, op, target string, fn func() (Sent, error)) error {
	e, err := r.run(adapter, op, target, fn)
	r.record(e, func(e spec.Edge) error { return r.appendEdgeContext(ctx, e) })
	return err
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

// record appends e through appendEdge, and logs a spool that cannot be
// written once.
func (r *Recorder) record(e spec.Edge, appendEdge func(spec.Edge) error) {
	if err := appendEdge(e); err != nil {
		if !r.failing.Swap(true) {
			log := r.Log
			if log == nil {
				log = logx.Discard()
			}
			log.Warn("an outside call was not recorded: the spool could not be written",
				"kind", e.Kind(), "project", r.Project, "err", err)
		}
		return
	}
	r.failing.Store(false)
}

// appendEdge writes e as one spool event, its fields the event's data.
func (r *Recorder) appendEdge(e spec.Edge) error {
	ev, err := r.event(e)
	switch {
	case err != nil:
		return err
	case r.Append != nil:
		return r.Append(ev)
	case r.Project == "":
		return spool.AppendMachine(r.Dirs, ev)
	}
	return spool.Append(r.Dirs, ev)
}

// appendEdgeContext is appendEdge, the spool's append made under ctx.
func (r *Recorder) appendEdgeContext(ctx context.Context, e spec.Edge) error {
	ev, err := r.event(e)
	switch {
	case err != nil:
		return err
	case r.Append != nil:
		return r.Append(ev)
	case r.Project == "":
		return spool.AppendMachineContext(ctx, r.Dirs, ev)
	}
	return spool.AppendContext(ctx, r.Dirs, ev)
}

// event is e as the spool event r appends, its fields the event's data.
func (r *Recorder) event(e spec.Edge) (spool.Event, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return spool.Event{}, err
	}
	var data map[string]any
	if err := json.Unmarshal(b, &data); err != nil {
		return spool.Event{}, err
	}
	return spool.Event{TS: e.Start, Project: r.Project, Kind: e.Kind(), Src: Src, Data: data}, nil
}
