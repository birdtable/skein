package claudebg

import "github.com/birdtable/skein/internal/kernel/spec"

// Open is false: this launcher names no command a person runs to reach one
// of its sessions, so skein open says nothing opens it. It runs nothing.
func (*Launcher) Open(spec.Handle) (spec.Command, bool) { return spec.Command{}, false }
