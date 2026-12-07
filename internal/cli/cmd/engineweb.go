package cmd

// engine web: Skein Web, the page every project on the machine is seen
// on, as the Engine serves it, in a process of its own that the Engine
// starts, starts again after an end, and ends at its stop. A test and the
// browser journeys run it on their own address and project.

import (
	"cmp"
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// EngineWeb serves Skein Web until ctx ends, the Engine's stop, on view's
// address and under view's guard, for o's --file, --all and --addr as view
// reads them. While anything answers on the address, a view started by its
// old unit among them, it says so once and waits, asking again every look
// (5 s when 0), and serves once the address is free: it does not end,
// which would have the Engine start it again and say both each time.
func EngineWeb(ctx context.Context, d paths.Dirs, o ViewOptions, look time.Duration) int {
	at, code := viewScope(d, o) //nolint:contextcheck // view.ListenAddr bounds its own lookup of localhost, at 2 s
	if code != 0 {
		return code
	}
	held := func() {
		con.Log("%s answers already, so Skein Web waits and takes it once it is free", con.Action("http://"+at.addr+"/"))
	}
	if !o.Probe.AwaitFree(ctx, at.listen, cmp.Or(look, 5*time.Second), held) {
		return 0 // the Engine stopped while the address was held
	}
	return serveWeb(ctx, d, o.Version, at, nil)
}
