// Package paths is where skein keeps its own files: Dirs, its folders, and
// each agent's binding and scratch under them. It
// is the kernel's (L0), so every layer may name a path through
// it. Where Claude keeps its files is the runtime's, never here (P12).
package paths

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
)

// ErrNoState is a binding asked of Dirs whose state folder was not read.
var ErrNoState = errors.New("skein's state folder is not known")

// safeName is a project's or an agent's name as skein.toml allows it, so a
// name from the environment cannot reach outside the state folder.
var safeName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// IsName is whether s is a project's or an agent's name as skein.toml
// allows it.
func IsName(s string) bool { return safeName.MatchString(s) }

// BindingIn is the binding under the state folder state, as Dirs.Binding
// has it. A state folder not read ("") is refused: a path under the working
// folder is no one's binding.
func BindingIn(state, project, agent string) (string, error) {
	if !safeName.MatchString(project) || !safeName.MatchString(agent) {
		return "", fmt.Errorf("%q and %q are not a project and an agent skein.toml allows", project, agent)
	}
	if state == "" {
		return "", ErrNoState
	}
	return filepath.Join(state, project, "agents", agent, "session.json"), nil
}
