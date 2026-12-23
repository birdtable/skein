package cmd

// What status ends with while the Engine is down: read from its files and
// the login service, never from the Engine, which it does not start.

import (
	"context"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineTraces reads what the Engine left in skein's state folder, which
// cmd/skein wires.
var EngineTraces func(state string) spec.EngineTraces //nolint:gochecknoglobals // wired by cmd/skein

// whyDown is whether the stopped Engine starts at login and how its last run
// ended, read from the file it left; "" where none ran here.
func whyDown(ctx context.Context, state string) string {
	if EngineTraces == nil {
		return ""
	}
	s, ran, err := EngineTraces(state).LastStop()
	return engine.WhyDown(s, ran, err, keptAtLogin(ctx))
}

// endStatus is status's end: the Engine's lines where it is
// down and needed, and the
// failure, saying unread, where the runtime's session list is unread, noList.
func endStatus(ctx context.Context, d paths.Dirs, needed bool, noList, unread string) int {
	if needed {
		printEngineDown(ctx, d)
	}
	if noList != "" {
		return ending.As(ending.Failed, ui.End(ui.Failed(unread+doctorLine)))
	}
	return 0
}

// printEngineDown says that the installed Engine is down, when it was last
// up, how it stopped and the end of its log, and the line that starts it.
func printEngineDown(ctx context.Context, d paths.Dirs) {
	if !loginServiceHere || EngineDoor == nil || EngineTraces == nil {
		return
	}
	s, down := engine.Down(ctx, EngineDoor(d.State), launchd(), EngineTraces(d.State))
	if !down {
		return
	}
	con.Log("")
	con.Info("%s", con.Attn("the Engine is down: "+toolCallsRefused))
	printEach(con.Note, "", s.Lines())
	con.Info("%s", reasons.StartIt())
}
