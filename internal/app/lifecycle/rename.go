package lifecycle

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// RenameAgent moves what names agent old under d's state folder to newName:
// its folder, binding and held notes (bound.RenameAgent), then the configs
// its starts kept.
func RenameAgent(ctx context.Context, d paths.Dirs, project, old, newName string) error {
	if err := bound.RenameAgent(ctx, d, project, old, newName); err != nil {
		return err
	}
	if err := configrecord.MoveAgent(ctx, d, project, old, newName); err != nil {
		return fmt.Errorf("its folder moved, and the configs its starts kept did not: %w", err)
	}
	return nil
}
