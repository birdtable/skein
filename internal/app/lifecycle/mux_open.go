package lifecycle

import "github.com/birdtable/skein/internal/kernel/spec"

// Open is the command of the launcher that holds h, the one its handle
// names, and false where no launcher in use is that one, or that one holds
// no session it can open. No other launcher is asked: a handle is its
// launcher's own. It runs nothing.
func (m *Mux) Open(h spec.Handle) (spec.Command, bool) {
	l, err := m.of(h.Launcher)
	if err != nil {
		return spec.Command{}, false
	}
	return l.Open(h)
}

// Holder is the launcher h's handle names, for a role asked of one launcher.
func (m *Mux) Holder(h spec.Handle) (spec.Launcher, error) { return m.of(h.Launcher) }
