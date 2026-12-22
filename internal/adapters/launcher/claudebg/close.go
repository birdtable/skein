package claudebg

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// noSession is what claude stop says of an id it holds no session for.
const noSession = "No session matching"

// stop is claude stop <key>, which ends the session's process and keeps
// its conversation. A session already stopped, or one claude does not
// hold, is stopped. Never claude rm, which deletes a worktree and judges
// the stand-down itself (R3).
func (l *Launcher) stop(ctx context.Context, key string) error {
	if !safeKey.MatchString(key) {
		return fmt.Errorf("%q is not a session id of claude's", key)
	}
	_, err := l.runner()(ctx, []string{Name, "stop", key})
	if e, ok := errors.AsType[*ExitError](err); ok && strings.Contains(e.Stdout+e.Stderr, noSession) {
		return nil
	}
	return err
}

// Close is claude stop, then the record marked closed. claude has no grace
// of its own: the caller has waited for the session to settle.
func (l *Launcher) Close(ctx context.Context, h spec.Handle, _ time.Duration) error {
	if err := spec.CheckHandle(Name, h); err != nil {
		return err
	}
	if err := l.stop(ctx, h.Key); err != nil {
		return err
	}
	return l.markClosed(h.Key)
}

// CloseSettled is Close after R3's check: a session whose Settled says it
// is not clean, pushed and stood down is refused with ErrNotSettled.
func (l *Launcher) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	if err := s.Check(); err != nil {
		return err
	}
	// R2: a session no record names is a person's, whatever key the handle
	// names, and is never closed; one claude cannot list is not read as
	// skein's.
	outs, err := l.Outside(ctx, "")
	if err != nil {
		return err
	}
	if err := spec.RefuseOutside(outs, h); err != nil {
		return err
	}
	return spec.CloseSettledOf(ctx, l, h, grace, s)
}

// CloseDead closes h only when claude lists no process for it, and refuses
// a live or unread one with ErrNotDead, touching nothing (R3).
func (l *Launcher) CloseDead(ctx context.Context, h spec.Handle) error {
	return spec.CloseDeadOf(ctx, l, h)
}
