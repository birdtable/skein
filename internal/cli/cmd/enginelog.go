package cmd

// engine logs: the end of the Engine's log. It only reads and starts
// nothing, and like every engine command it is a person's.

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineLogs asks the running Engine for its log, which cmd/skein wires.
var EngineLogs func(state string) spec.EngineLogs //nolint:gochecknoglobals // wired by cmd/skein

// followEvery is how often engine logs -f reads the log again.
var followEvery = time.Second //nolint:gochecknoglobals // a seam the tests set

// EngineLog prints the last lines of the Engine's log, and with follow
// each line written after them, until interrupted.
func EngineLog(ctx context.Context, d paths.Dirs, follow bool) int {
	code := engineLog(ctx, d, os.Getenv("SKEIN_AGENT")) //nolint:forbidigo // who runs the command, as engine start reads it
	if code != 0 || !follow {
		return code
	}
	return followLog(ctx, d)
}

// followLog prints what the log gains after what engineLog printed.
func followLog(ctx context.Context, d paths.Dirs) int {
	ctx, stop := proc.StopContext(ctx)
	defer stop()
	var shown []string
	for first := true; ; first = false {
		tail, err := engine.Log(ctx, EngineLogs(d.State), EngineTraces(d.State))
		if ctx.Err() != nil {
			return 0
		}
		if err != nil {
			return ending.As(ending.Failed, ui.Die("the Engine's log could not be read: %v", err))
		}
		if !first {
			for _, l := range after(shown, tail.Lines) {
				con.Log("%s", l)
			}
		}
		shown = tail.Lines
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(followEvery):
		}
	}
}

// after is the lines of now that follow shown: all but the longest start
// of now that shown ends with.
func after(shown, now []string) []string {
	for n := min(len(shown), len(now)); n > 0; n-- {
		if slices.Equal(shown[len(shown)-n:], now[:n]) {
			return now[n:]
		}
	}
	return now
}

// engineLog is EngineLog with who, the command's SKEIN_AGENT, read.
func engineLog(ctx context.Context, d paths.Dirs, who string) int {
	if who != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("the Engine's log was not read: "+who+" is an agent, and the engine commands are a person's")))
	}
	if EngineLogs == nil || EngineTraces == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("this skein can't read the Engine's log: it has no reader of it, or no state folder"))
	}
	tail, err := engine.Log(ctx, EngineLogs(d.State), EngineTraces(d.State))
	for _, l := range tail.Lines {
		con.Log("%s", l)
	}
	for _, n := range tail.Notes {
		con.Info("%s", con.Attn(n))
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the Engine's log could not be read: %v", err))
	}
	return 0
}
