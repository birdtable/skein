package lifecycle

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// RenameAgent moves what names agent old under d's state folder to newName:
// its folder, binding and held notes (bound.RenameAgent), then the configs
// its starts kept. The old name is kept in the folder first, for the brief to find the
// NOW lines written under it, so a write that fails leaves everything where it was.
func RenameAgent(ctx context.Context, d paths.Dirs, project, old, newName string) error {
	from, err := d.Agent(project, old)
	if err != nil {
		return err
	}
	if err := agentdir.KeepFormer(from, old, time.Now()); err != nil {
		return fmt.Errorf("nothing moved, as its old name could not be kept: %w", err)
	}
	if err := bound.RenameAgent(ctx, d, project, old, newName); err != nil {
		return err
	}
	if err := configrecord.MoveAgent(ctx, d, project, old, newName); err != nil {
		return fmt.Errorf("its folder moved, and the configs its starts kept did not: %w", err)
	}
	return nil
}
