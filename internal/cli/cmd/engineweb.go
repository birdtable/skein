package cmd

// engine web: Skein Web, the page every project on the machine is seen
// on, as the Engine serves it, in a process of its own that the Engine
// starts, starts again after an end, and ends at its stop.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// EngineWebOptions are engine web's flags.
type EngineWebOptions struct {
	// Addr is --addr, "" when it was not given: machine.toml's view_addr,
	// then the default.
	Addr    string
	Version string
}

// EngineWeb serves Skein Web, every project on the machine, until ctx
// ends, the Engine's stop, on view's address and under view's guard: view
// --all, which the Engine runs.
func EngineWeb(ctx context.Context, d paths.Dirs, o EngineWebOptions) int {
	return View(ctx, d, ViewOptions{All: true, Addr: o.Addr, Version: o.Version})
}
