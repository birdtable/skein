package process

// The engine's rest: asked once a Tick, it ends its own run after one whole
// grace in which nothing needed it.

import (
	"context"
	"time"
)

// A reasonToStay says why the engine is needed now, "" where it is not. An
// error is a source that could not be read.
type reasonToStay func(ctx context.Context) (why string, err error)

// resting is how long the engine has gone with no reason to stay: since is
// when the first ask with none was made, zero while there is one.
type resting struct {
	grace time.Duration
	since time.Time
}

// rests is whether the engine may end at at, told why it is needed then, ""
// for nothing: once a whole grace has passed with no reason, and a reason
// starts the grace again.
func (r *resting) rests(at time.Time, why string) bool {
	if why != "" {
		r.since = time.Time{}
		return false
	}
	if r.since.IsZero() {
		r.since = at
	}
	return at.Sub(r.since) >= r.grace
}

// heldUp is the first reason from gives, "" where none does. A source that
// can't be read is a reason, since an unread session is never a stopped one
// (R5).
func heldUp(ctx context.Context, from []reasonToStay) string {
	for _, f := range from {
		why, err := f(ctx)
		if err != nil {
			return "what needs the Engine could not be read: " + err.Error()
		}
		if why != "" {
			return why
		}
	}
	return ""
}
