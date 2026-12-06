package superset

import "github.com/birdtable/skein/internal/kernel/spec"

// Open is superset workspaces open on the id of a workspace Superset holds,
// and false for another launcher's handle or a handle with no key. It runs
// nothing: the command is for the person's terminal (D8, D22).
func (*Launcher) Open(h spec.Handle) (spec.Command, bool) {
	if h.Launcher != "superset" || h.Key == "" {
		return spec.Command{}, false
	}
	return spec.Command{Argv: []string{"superset", "workspaces", "open", h.Key, "--local"}}, true
}
