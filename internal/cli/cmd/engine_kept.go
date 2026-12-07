package cmd

// What skein-engine keeps of a fleet for its commands: the messages its
// agents send, counted, and the CI runs they wait on.

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineKept is the client of what the Engine whose state folder it is
// given keeps; cmd/skein wires engineclient's.
var EngineKept func(state string) spec.EngineKept //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// engineKept is the Engine's record in the state folder state, one that
// answers nothing where none is wired.
func engineKept(state string) spec.EngineKept {
	if EngineKept == nil {
		return unwiredKept{}
	}
	return EngineKept(state)
}

// unwiredKept is no Engine to ask: each call is spec.ErrEngineDown.
type unwiredKept struct{}

func (unwiredKept) down() error { return fmt.Errorf("%w: none is wired", spec.ErrEngineDown) }

// CountSend is spec.SendLog's.
func (u unwiredKept) CountSend(context.Context, spec.SendCount) (int, error) { return 0, u.down() }

// PutWait is spec.WaitRecord's.
func (u unwiredKept) PutWait(context.Context, string, spec.Wait) error { return u.down() }

// RemoveWait is spec.WaitRecord's.
func (u unwiredKept) RemoveWait(context.Context, string, spec.Wait) error { return u.down() }

// Waits is spec.WaitRecord's.
func (u unwiredKept) Waits(context.Context, string) ([]spec.Wait, error) { return nil, u.down() }
