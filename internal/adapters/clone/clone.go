// Package clone fills spec.Cloner. The build wires None: a copy-on-write
// clone is a system call that differs by system, and skein names no system
// (arch.ports.24), so the clone that fills it is platform's module's
// (register G-641). Until then every worktree runs its setup step itself.
package clone

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Cloner = None{}

// None clones nothing: every Clone is spec.ErrNoClone.
type None struct{}

// Clone is spec.ErrNoClone, with nothing written.
func (None) Clone(context.Context, string, string) error { return spec.ErrNoClone }
