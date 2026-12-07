package cmd

// engine web: Skein Web, the page every project on the machine is seen
// on, as the Engine serves it, in a process of its own that the Engine
// starts, starts again after an end, and ends at its stop.

import (
	"cmp"
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/view"
)

// EngineWebOptions are engine web's flags, and what a test hands in.
type EngineWebOptions struct {
	// Addr is --addr, "" when it was not given: machine.toml's view_addr,
	// then the default.
	Addr    string
	Version string
	// Probe asks whether a view answers: nil for view.Probe. Look is how
	// often it asks again while one does: 5 s when 0.
	Probe view.Prober
	Look  time.Duration
}

// EngineWeb serves Skein Web, every project on the machine, until ctx
// ends, the Engine's stop, on view's address and under view's guard: view
// --all, which the Engine runs. While anything answers on the address, a
// view started by hand or by its own unit among them, it says so once and
// waits, looking again, and serves once the address is free: it does not
// end, which would have the Engine start it again and say both each time.
func EngineWeb(ctx context.Context, d paths.Dirs, o EngineWebOptions) int {
	addr := cmp.Or(o.Addr, viewAddr(d))
	held := func() {
		con.Log("%s answers already, so Skein Web waits and takes it once it is free", con.Action("http://"+addr+"/"))
	}
	if listen, err := view.ListenAddr(addr); err == nil && !o.Probe.AwaitFree(ctx, listen, cmp.Or(o.Look, 5*time.Second), held) { //nolint:contextcheck // ListenAddr bounds its own lookup of localhost, at 2 s
		return 0 // the Engine stopped while the address was held
	}
	return View(ctx, d, ViewOptions{All: true, Addr: addr, Version: o.Version, Probe: o.Probe})
}
