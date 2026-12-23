package superset

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Attacher = (*Launcher)(nil)

// Back is "": Superset shows the session in its own window.
func (*Launcher) Back(context.Context, spec.Handle) string { return "" }

// Attach has Superset open h's workspace in its window, which answers at once.
// The person's terminal stays as it is.
func (l *Launcher) Attach(ctx context.Context, h spec.Handle, _ spec.Terminal) error {
	if err := spec.CheckHandle(l.Name(), h); err != nil {
		return err
	}
	c, ok := l.Open(h)
	if !ok {
		return spec.ErrNotSupported
	}
	_, err := l.Run(ctx, c.Argv)
	return err
}
