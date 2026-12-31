package main

// The fleets' readings and the reads held for a note as this process's own
// code reaches them: in the door's memory, handed over once it is open, never
// over its own socket. Another state folder's are its Engine's, reached over
// its socket.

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
