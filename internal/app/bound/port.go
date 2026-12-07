package bound

import "github.com/birdtable/skein/internal/kernel/spec"

// Wire wires Read as the build's spec.BindingRead.
func Wire() func() { return spec.RegisterBindingRead(Read) }
