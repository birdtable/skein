package cmd

// skein agent brief <agent> --size: what a start puts in the agent's context before
// any work, part by part, read only (internal/app/startctx).

import (
	"context"
	"io"
	"strings"

	"github.com/birdtable/skein/internal/app/startctx"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// FloorOptions are skein agent brief's: the roster file, the agent, and
// whether to print the answer as JSON.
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
	if bi, ok := hook.Gather(context.Background(), &hook.Project{Tree: t}, o.Agent, hook.Machine(d)); ok { //nolint:forbidigo // the command has no context of its own
		in.Brief, in.BriefMax = &bi, t.Formation.BriefMaxChars()
	}
	if found, _, _, err := machineHomes(d); err == nil {
		in.Settings.Home, _ = found.HomeOf(e.Account) //nolint:errcheck // a home not told is a part unread, which the reader says
	}
	in.Runtime, _ = spec.Wired.RuntimeStartContext(e.Runtime) //nolint:errcheck // nil is a runtime that says nothing, which Read says
	r := startctx.Read(in)
	if o.JSON {
		return printJSON(r)
	}
	for _, l := range startctx.Lines(in.Agent, r, in.CharsPerToken) {
		con.Log("%s", l)
	}
	return 0
}

// BriefShown is skein agent brief --json: the brief a start gives the agent.
type BriefShown struct {
	Fleet string `json:"fleet"`
	Agent string `json:"agent"`
	Brief string `json:"brief"`
}

// AgentBrief prints the brief a start gives the agent, made now by the hook's own
// code, so what is unread to a start is unread here.
func AgentBrief(ctx context.Context, d paths.Dirs, o FloorOptions) int {
	t, code := loadTree(d, o.File) //nolint:contextcheck // it reads the roster's files under no context
	if t == nil {
		return code
	}
	if code := refuseNoun(t, o.Agent, false); code != 0 {
		return code
	}
	if _, err := t.Resolve(o.Agent); err != nil {
		return ending.As(ending.Usage, ui.Die("%v", err))
	}
	text := hook.Brief(ctx, &hook.Project{Tree: t}, o.Agent, hook.Machine(d))
	if text == "" {
		return ending.As(ending.Failed, ui.Die("%s has no brief: only an agent of the roster is given one", o.Agent))
	}
	if o.JSON {
		return printJSON(BriefShown{Fleet: t.Formation.Project, Agent: o.Agent, Brief: text})
	}
	_, _ = io.WriteString(configOut(), strings.TrimRight(text, "\n")+"\n") //nolint:errcheck // a stdout that fails has no one to tell
	return 0
}
