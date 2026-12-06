package tmux

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// CloseSettled is Close after R3's check: a session whose Settled says it
// is not clean, pushed and stood down is refused with ErrNotSettled.
func (t *Launcher) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	if err := s.Check(); err != nil {
		return err
	}
	// R2: a session with no skein label is a person's, whatever key the
	// handle names, and is never closed; one tmux cannot list is not read
	// as skein's.
	outs, err := t.Outside(ctx, "")
	if err != nil {
		return err
	}
	if err := spec.RefuseOutside(outs, h); err != nil {
		return err
	}
	return spec.CloseSettledOf(ctx, t, h, grace, s)
}

// CloseDead closes h only when tmux's pane_dead reads its process as gone, and refuses a
// live or unread one with ErrNotDead, touching nothing (R3).
func (t *Launcher) CloseDead(ctx context.Context, h spec.Handle) error {
	return spec.CloseDeadOf(ctx, t, h)
}
