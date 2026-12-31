//go:build cgo

package main

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// startsBound is a fleet's database as the Engine writes to it: an agent's
// session's start goes in with the binding it makes, by the hook's rules and
// the process table's reading of liveness, decided here and not in the
// database (hooks.PutStart). Every other event goes in as it is.
type startsBound struct{ *store.Writer }

// PutEvent is the writer's, and a start's with its binding.
func (b startsBound) PutEvent(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	if hooks.Binds(e) {
		return hooks.PutStart(ctx, b.Writer, e, payload, proc.Alive)
	}
	return b.Writer.PutEvent(ctx, e, payload)
}

// PutEventLater is the writer's; a start goes in as a request all the same,
// since its agent's next move waits for it.
func (b startsBound) PutEventLater(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	if hooks.Binds(e) {
		return hooks.PutStart(ctx, b.Writer, e, payload, proc.Alive)
	}
	return b.Writer.PutEventLater(ctx, e, payload)
}
