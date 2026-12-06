package observe

import (
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Cleared is whether agent's last SessionStart was a /clear, which minted a
// new session; a binding that cannot be read says no.
func Cleared(d paths.Dirs, project, agent string) bool {
	b, err := bound.Read(d, project, agent)
	return err == nil && b.Source == "clear"
}
