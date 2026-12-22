package claudebg

import "github.com/birdtable/skein/internal/kernel/spec"

// Open is claude attach on the session's short id, and false for another
// launcher's handle or one with no id claude would take. It runs nothing:
// the command is for the person's terminal.
func (*Launcher) Open(h spec.Handle) (spec.Command, bool) {
	if h.Launcher != Name || !safeKey.MatchString(h.Key) {
		return spec.Command{}, false
	}
	return spec.Command{Argv: []string{Name, "attach", h.Key}}, true
}
