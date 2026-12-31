package main

// The fleets' readings, the reads held for a note, the fleets owned and the
// stream of their commits as this process's own code reaches them: from the
// door, handed over once it is open, never over its own socket. Another state
// folder's are its Engine's, reached over its socket.

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineReadings = (*ownRows)(nil)

// handInside gives r what the door holds in memory.
func (r *ownRows) handInside(in *door.Inside) { r.inside.Store(in) }

// doorHeld is what the door holds; before it is handed over the Engine is not
// up yet.
func (r *ownRows) doorHeld() (*door.Inside, error) {
	in := r.inside.Load()
	if in == nil {
		return nil, fmt.Errorf("the engine's socket is not open yet: %w", spec.ErrEngineDown)
	}
	return in, nil
}

// wireReadings is the way to the fleets' readings for the state folder state,
// in place of the socket the two programs' shared wiring gives. It returns a
// function that puts back what was wired before.
func wireReadings(r *ownRows, state string) func() {
	prior := cmd.EngineReadings
	cmd.EngineReadings = func(at string) cmd.ReadingRows {
		if at == state {
			return r
		}
		return engineclient.AtSocket(at)
	}
	restore := spec.RegisterReadings(func(at string) spec.Readings {
		if at == state {
			return r
		}
		return engineclient.AtSocket(at)
	})
	return func() {
		cmd.EngineReadings = prior
		restore()
	}
}

// wireDoor is the way to this Engine's own answer of whether it is up, the
// fleets it owns and their commits, for the state folder state, in place of
// the socket. A command handed to an Engine still goes over it. It returns a
// function that puts back what was wired before.
func wireDoor(r *ownRows, state string) func() {
	door, stream := cmd.EngineDoor, cmd.EngineStream
	cmd.EngineDoor = func(at string) spec.EngineDoor {
		if at != state {
			return door(at)
		}
		own := ownEngine{rows: r}
		if door != nil { // none in a build with no client: the rest of the door is then not there to call
			own.EngineDoor = door(at)
		}
		return own
	}
	cmd.EngineStream = func(at string) spec.EngineStream {
		if at == state {
			return ownEngine{rows: r}
		}
		return stream(at)
	}
	return func() { cmd.EngineDoor, cmd.EngineStream = door, stream }
}

// ownEngine is this Engine as its own code asks it. The calls it has no
// method for are the embedded client's.
type ownEngine struct {
	spec.EngineDoor
	rows *ownRows
}

// Up is spec.EngineDoor's.
func (e ownEngine) Up(context.Context) error {
	_, err := e.rows.doorHeld()
	return err
}

// Fleets is spec.EngineDoor's.
func (e ownEngine) Fleets(context.Context) (spec.EngineFleets, error) {
	in, err := e.rows.doorHeld()
	if err != nil {
		return spec.EngineFleets{}, err
	}
	return in.Fleets(), nil
}

// Follow is spec.EngineStream's.
func (e ownEngine) Follow(ctx context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
	in, err := e.rows.doorHeld()
	if err != nil {
		return nil, err
	}
	return in.Follow(ctx, after)
}

// PutReading is spec.EngineReadings'.
func (r *ownRows) PutReading(ctx context.Context, m spec.EngineReadingPut) error {
	in, err := r.doorHeld()
	if err != nil {
		return err
	}
	return in.PutReading(ctx, m)
}

// Reading is spec.EngineReadings'.
func (r *ownRows) Reading(ctx context.Context, project string) (spec.EngineReading, error) {
	in, err := r.doorHeld()
	if err != nil {
		return spec.EngineReading{}, err
	}
	return in.Reading(ctx, project)
}
