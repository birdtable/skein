package claudebg

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// CloseSettled checks R3's proof, then answers what Close does: this
// launcher runs nothing, so a settled session is ErrNotBuilt.
func (l *Launcher) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	return spec.CloseSettledOf(ctx, l, h, grace, s)
}

// CloseDead is spec.ErrNotBuilt: with nothing started there is no dead pane to
// close, and it never closes what it cannot read.
func (*Launcher) CloseDead(context.Context, spec.Handle) error { return spec.ErrNotBuilt }
