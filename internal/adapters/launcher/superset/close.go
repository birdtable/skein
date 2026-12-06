package superset

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// CloseSettled is Close after R3's check: a session whose Settled says it
// is not clean, pushed and stood down is refused with ErrNotSettled.
func (s *Launcher) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, proof spec.Settled) error {
	if err := proof.Check(); err != nil {
		return err
	}
	// R2: a workspace without skein's tag is a person's, whatever key the
	// handle names, and is never closed; one Superset cannot list is not
	// read as skein's.
	all, err := s.workspaces(ctx, "")
	if err != nil {
		return fmt.Errorf("%w: %w", spec.OutsideUnread(s.Name()), err)
	}
	if w, ok := all[h.Key]; ok && !w.skeinTagged() {
		return spec.RefuseOutside([]spec.Outside{{Launcher: s.Name(), Key: w.ID, Name: cmp.Or(w.Name, w.ID)}}, h)
	}
	return spec.CloseSettledOf(ctx, s, h, grace, proof)
}

// CloseDead closes h only when Superset's terminal list reads its process as gone, and refuses a
// live or unread one with ErrNotDead, touching nothing (R3).
func (s *Launcher) CloseDead(ctx context.Context, h spec.Handle) error {
	return spec.CloseDeadOf(ctx, s, h)
}
