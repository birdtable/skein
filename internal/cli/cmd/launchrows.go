package cmd

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// errNoLaunches is a binary that wired no launches.
var errNoLaunches = errors.New("this skein has no client of the Engine's launches")

// launchRows calls do with the launches of d's Engine, bounded by
// launchWait, for a caller that is handed no context.
func launchRows(d paths.Dirs, do func(ctx context.Context, rows spec.LaunchRows) error) error {
	return launchRowsOf(context.Background(), d, do) //nolint:forbidigo // go.concurrency.1: bounded by launchWait; the callers hand in no context
}

// launchRowsOf is launchRows within ctx.
func launchRowsOf(ctx context.Context, d paths.Dirs, do func(ctx context.Context, rows spec.LaunchRows) error) error {
	if EngineLaunches == nil {
		return errNoLaunches
	}
	ctx, cancel := context.WithTimeout(ctx, launchWait)
	defer cancel()
	return do(ctx, EngineLaunches(d.State))
}
