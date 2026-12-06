package fake

import "github.com/birdtable/skein/internal/kernel/spec"

// Open is the command for a session this fake holds, and false for another
// launcher's handle or a session it does not hold. It runs nothing.
func (f *Launcher) Open(h spec.Handle) (spec.Command, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if h.Launcher != f.Name() {
		return spec.Command{}, false
	}
	if _, ok := f.sessions[h.Key]; !ok {
		return spec.Command{}, false
	}
	return spec.Command{Argv: []string{f.Name(), "open", h.Key}}, true
}
