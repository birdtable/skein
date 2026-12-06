package lifecycle

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// CloseSettled is the handle's launcher's, which checks s first.
func (m *Mux) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	l, err := m.of(h.Launcher)
	if err != nil {
		return err
	}
	return l.CloseSettled(ctx, h, grace, s)
}

// CloseDead is the handle's launcher's, where it can close a dead pane;
// one that cannot is ErrNotSupported and nothing is closed.
func (m *Mux) CloseDead(ctx context.Context, h spec.Handle) error {
	l, err := m.of(h.Launcher)
	if err != nil {
		return err
	}
	d, ok := spec.RoleOf[spec.DeadCloser](l)
	if !ok {
		return spec.ErrNotSupported
	}
	return d.CloseDead(ctx, h)
}
