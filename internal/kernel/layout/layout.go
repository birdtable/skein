// Package layout names the ways an agent's Superset workspace may be laid
// out: one word the project's config and the launcher share,
// so a value skein.toml takes is one the launcher can make. It imports
// nothing of skein's outside the kernel.
package layout

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

const (
	// Clone is a workspace on the project's own clone, tagged for the
	// project: the layout every agent had before layouts, and the default.
	Clone = "clone"
	// Session is a workspace with no repo and no git, tagged for the
	// project, its terminal in the agent's own folder.
	Session = "session"
)

// Built are the layouts the launcher makes, the final set (#644), in the
// order the words name them.
func Built() []string { return []string{Clone, Session} }

// droppedWhy is why a layout that was designed and then ruled out is not
// made, "" for any other word: worktree, dropped by the operator on 6
// December (#644).
func droppedWhy(v string) string {
	if v == "worktree" {
		return "Superset has no create at an existing folder, and archiving a worktree workspace removes its folder with any uncommitted work (R3)"
	}
	return ""
}

// The keys a layout is set with, as a refusal names them: the project's,
// and an agent's own.
const (
	ProjectKey = "[superset] workspaces"
	AgentKey   = "superset_workspaces"
)

// Of is the layout an agent's workspace has: the agent's own, else the
// project's, else Clone.
func Of(agent, project string) string {
	switch {
	case agent != "":
		return agent
	case project != "":
		return project
	}
	return Clone
}

// Check is why v, set at key, is not a layout skein can make, and "" when
// it is one or is unset. A layout that was ruled out is refused saying why,
// and one skein does not know is refused by name.
func Check(key, v string) string {
	switch {
	case v == "" || slices.Contains(Built(), v):
		return ""
	case droppedWhy(v) != "":
		return fmt.Sprintf("%s %q is not a layout skein makes: %s. Use one of %s", key, v, droppedWhy(v), strings.Join(Built(), ", "))
	}
	msg := fmt.Sprintf("%s %q is not a layout skein knows: one of %s", key, v, strings.Join(Built(), ", "))
	if s := nearest.Name(v, Built()); s != "" {
		msg += ". Did you mean " + s + "?"
	}
	return msg
}
