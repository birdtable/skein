package fake

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// CloseSettled is Close after R3's check: a session whose Settled says it
// is not clean, pushed and stood down is refused with ErrNotSettled. Under
// CloseUnsettled it skips the check.
func (f *Launcher) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	if f.Mode == CloseUnsettled {
		return f.Close(ctx, h, grace)
	}
	return spec.CloseSettledOf(ctx, f, h, grace, s)
}

// CloseDead closes h only when the fake reads its process as gone, and refuses a
// live or unread one with ErrNotDead, touching nothing (R3).
func (f *Launcher) CloseDead(ctx context.Context, h spec.Handle) error {
	return spec.CloseDeadOf(ctx, f, h)
}
