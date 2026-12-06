package claudebg

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// trustFirst gives the folder c starts in its trust record before the argv
// is built or anything runs (G-608, G-050): a background session has no pane
// to answer the prompt in. Only the runtime's own Truster writes, and only the
// folder's trust record, never a login (R6). A write it refuses stops the start
// with the reason. With no Truster or no home there is nothing to give.
func (l *Launcher) trustFirst(ctx context.Context, c spec.Command) error {
	if l.Trust == nil || l.Home == "" {
		return nil
	}
	if _, err := l.Trust.Trust(ctx, l.Home, c.Dir); err != nil {
		return fmt.Errorf("trusting its folder: %w", err)
	}
	return nil
}
