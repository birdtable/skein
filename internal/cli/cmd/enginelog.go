package cmd

// engine log: the end of the Engine's log. It only reads and starts
// nothing, and like every engine command it is a person's.

import (
	"context"
	"os"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineLogs asks the running Engine for its log, which cmd/skein wires.
var EngineLogs func(state string) spec.EngineLogs //nolint:gochecknoglobals // wired by cmd/skein

// EngineLog prints the last lines of the Engine's log.
func EngineLog(ctx context.Context, d paths.Dirs) int {
	return engineLog(ctx, d, os.Getenv("SKEIN_AGENT")) //nolint:forbidigo // who runs the command, as engine start reads it
}

// engineLog is EngineLog with who, the command's SKEIN_AGENT, read.
func engineLog(ctx context.Context, d paths.Dirs, who string) int {
	if who != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused("the Engine's log was not read: "+who+" is an agent, and the engine commands are a person's")))
	}
	if EngineLogs == nil || EngineTraces == nil || d.State == "" {
		return ending.As(ending.Failed, ui.Die("this skein can't read the Engine's log: it has no reader of it, or no state folder"))
	}
	traces := EngineTraces(d.State)
	lines, unread, err := engine.Log(ctx, EngineLogs(d.State), traces)
	if unread != nil {
		con.Info("%s", con.Attn("not read: the Engine: "+unread.Error()+"; this is its log's file"))
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the Engine's log could not be read: %v", err))
	}
	for _, l := range lines {
		con.Log("%s", l)
	}
	// What the process printed outside its day log, a panic's trace among
	// it, is in the file its unit keeps: named where it holds anything.
	switch panics, err := traces.Panics(); {
	case err != nil:
		con.Info("%s", con.Attn("not read: the Engine's panic file: "+err.Error()))
	case panics != "":
		con.Info("%s", con.Attn("the Engine printed outside its log, as a crash's trace, in "+panics))
	}
	return 0
}
