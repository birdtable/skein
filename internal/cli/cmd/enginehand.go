package cmd

// What a Command carries beside its command's own args, and its hand-off:
// the caller's folders, which the worker reads the same or declines it,
// and the wait for what the worker did.

import (
	"context"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hand is fl's c, of actions planned actions, handed on in a hand-over's
// environment (launchdEnv), and a line past the bound.
func hand(ctx context.Context, door spec.EngineDoor, fl *crew, c spec.EngineCommand, actions int) (spec.EngineApplied, enginecmd.Handed, error) {
	c.Env = engine.Unset(launchdEnv(fl.Dirs), slices.Concat(spec.EnvSettings, spec.Wired.Runtime("").Env.EnvSettings())...) // what the caller has unset, its worker has too
	bound := enginecmd.Within(max(enginecmd.Bound(actions), handFloor(ctx)), fl.by, fleetNow())
	return enginecmd.Hand(ctx, door, c, fleetNow, bound, func(t enginecmd.Told) {
		if t == enginecmd.Taken {
			return
		}
		con.Info("%s", con.Note(fmt.Sprintf("the Engine's worker is applying this; waiting up to %s in all", bound)))
	})
}

// The args every Command carries beside its command's own: what the
// caller reads that the worker reads from its own environment.
const (
	argAgent       = "agent"
	argPastLimit   = "past-limit"
	argConfig      = "config"
	argRuntimeHome = "runtime-home"
)

// runtimeHome is the runtime's home the environment ctx carries names, as
// the runtime reads it from home, the person's folder: "" where none is
// read.
func runtimeHome(ctx context.Context, home string) string {
	e, err := environ.From(ctx)
	if err != nil {
		return ""
	}
	h, _ := spec.Wired.Runtime("").Homes.EnvHome(e, home) //nolint:errcheck // a home not read is the empty Home, whose Dir is ""
	return h.Dir
}

// declined is why the worker, with d and the environment of ctx, takes nothing of c:
// where c's caller read another config folder or another runtime home, ""
// where it reads the same.
func declined(ctx context.Context, c spec.EngineCommand, d paths.Dirs) string {
	switch home := runtimeHome(ctx, d.Home); {
	case c.Args[argConfig] != d.Config:
		return fmt.Sprintf("the command reads its config from %s, and the worker from %s", c.Args[argConfig], d.Config)
	case c.Args[argRuntimeHome] != home:
		return fmt.Sprintf("the command names the runtime's home %q, and the worker %q", c.Args[argRuntimeHome], home)
	}
	return ""
}
