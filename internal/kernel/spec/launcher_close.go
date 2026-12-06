package spec

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Closer is the Launcher's role for closing a settled session. CloseSettled
// takes the caller's proof with the handle, so a close without a verified
// stand-down does not compile (R3, D7). Close stays beside it for its
// callers.
type Closer interface {
	// CloseSettled ends h, waiting up to grace, only if s.Check is nil: a
	// session that is not settled is refused with ErrNotSettled and Check's
	// words, and nothing is touched. Closing a closed session is not an
	// error.
	CloseSettled(ctx context.Context, h Handle, grace time.Duration, s Settled) error
}

// ErrNotDead is a CloseDead refused because the session's process is alive
// or its state could not be read: a live one is never closed (R3, R5).
var ErrNotDead = errors.New("not dead")

// A DeadCloser is a launcher that closes a pane whose process has ended,
// which a restart finds and is not a close of a stand-down. It is outside
// Launcher, so a launcher that has no such pane need not answer it. A
// session still running, or whose state could not be read, is refused with
// ErrNotDead and left as it is.
type DeadCloser interface {
	CloseDead(ctx context.Context, h Handle) error
}

// DeadState is the part of a launcher CloseDeadOf reads and closes through.
type DeadState interface {
	State(ctx context.Context, h Handle) (Holding, Handle, error)
	Close(ctx context.Context, h Handle, grace time.Duration) error
}

// CloseDeadOf is every launcher's CloseDead: read h's state first, close
// only when the launcher says its process is gone, and refuse a held or
// unread one without calling Close.
func CloseDeadOf(ctx context.Context, l DeadState, h Handle) error {
	hold, h, err := l.State(ctx, h)
	if err != nil {
		return fmt.Errorf("%w: its state is unread: %w", ErrNotDead, err)
	}
	switch hold.Is {
	case HoldGone:
		return l.Close(ctx, h, 0)
	case HoldHeld:
		return fmt.Errorf("%w: %s is still running: left as it is", ErrNotDead, h.Agent)
	}
	return fmt.Errorf("%w: %s is unread: left as it is", ErrNotDead, h.Agent)
}

// CloseSettledOf is every launcher's CloseSettled: s.Check first, then the
// launcher's close.
func CloseSettledOf(ctx context.Context, l interface {
	Close(ctx context.Context, h Handle, grace time.Duration) error
}, h Handle, grace time.Duration, s Settled) error {
	if err := s.Check(); err != nil {
		return err
	}
	return l.Close(ctx, h, grace)
}
