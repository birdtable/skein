package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// maxBrief is the brief's budget (internal/brief).
const maxBrief = brief.Max

// Brief is the brief for project's agent, "" when the project is not in
// the registry, its config does not read, or it declares no such agent:
// the hook fails open and says nothing it could not read (R9).
func Brief(d paths.Dirs, project, agent string) string {
	p, err := hook.LoadProject(d, project)
	if err != nil {
		return ""
	}
	return hooks.Brief(context.Background(), p, agent, hook.BriefDeps(d)) //nolint:forbidigo // the command has no context of its own, as on main (#3455: the line only takes the run's Dirs)
}
