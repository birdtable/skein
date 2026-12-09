package cmd

// skein hook floor <agent>: what a start puts in the agent's context before
// any work, part by part, read only (internal/app/startctx).

import (
	"context"

	"github.com/birdtable/skein/internal/app/startctx"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// FloorOptions are skein hook floor's: the roster file, the agent, and
// whether to print the parts as JSON.
type FloorOptions struct {
	File, Agent string
	JSON        bool
}

// Floor prints agent's start context by part. A part it could not read is
// said unread, never 0 (R5).
func Floor(d paths.Dirs, o FloorOptions) int {
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	e, err := t.Resolve(o.Agent)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%v", err))
	}
	in := startctx.In{Agent: t.Formation.Project + "/" + o.Agent, Skills: hook.Skills(), RuntimeName: e.Runtime, CharsPerToken: t.Formation.CharsPerToken(),
		Settings: spec.SettingsSpec{PluginsEnabled: e.PluginsEnabled, SkillsEnabled: e.SkillsEnabled, Dir: rosterFolder(d, t.Formation)(o.Agent)}}
	if in.Brief = hook.Brief(context.Background(), &hook.Project{Tree: t}, o.Agent, hook.Machine(d)); in.Brief == "" { //nolint:forbidigo // the command has no context of its own
		in.BriefWhy = "skein could not render it from the roster"
	}
	if found, _, _, err := machineHomes(d); err == nil {
		in.Settings.Home, _ = found.HomeOf(e.Account) //nolint:errcheck // a home not told is a part unread, which the reader says
	}
	in.Runtime, _ = spec.Wired.RuntimeStartContext(e.Runtime) //nolint:errcheck // nil is a runtime that says nothing, which Read says
	parts := startctx.Read(in)
	if o.JSON {
		return printJSON(parts)
	}
	for _, l := range startctx.Lines(in.Agent, parts, in.CharsPerToken) {
		con.Log("%s", l)
	}
	return 0
}
