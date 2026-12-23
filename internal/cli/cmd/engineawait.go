package cmd

// The wait for an Engine that its login unit starts. The service may sit out
// the unit's pause before it runs the program again, so the wait is that
// pause and a slow start together, and a person is told what it is for.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// unitSaysAfter is how long the wait for a unit's Engine goes on before it
// says what it waits for: most starts answer sooner.
const unitSaysAfter = 3 * time.Second

// awaitUnit waits for the Engine, which the service was asked to start as
// the unit label, to answer on door, saying through tell after a few seconds
// what it waits for and until when. Past the wait an Engine its service may
// still start is spec.ErrEngineRestarting, and one it won't
// spec.ErrEngineDown.
func awaitUnit(ctx context.Context, d paths.Dirs, door spec.EngineDoor, label string, tell teller) error {
	mc, _ := thisMachineConfig(d) //nolint:errcheck // one that can't be read sets no pause, and the unit's default stands; setup and doctor name it
	restart := mc.Engine.ServiceRestart()
	wait := restart.StartWait()
	began := time.Now()
	by := began.Add(wait)
	if err := door.Await(ctx, began.Add(unitSaysAfter)); !errors.Is(err, spec.ErrEngineDown) {
		return unitAnswer(label, err)
	}
	tell.waits(fmt.Sprintf("waiting for %s to run the Engine, until %s: its login service can pause up to %s before it starts it again",
		label, by.Format(time.TimeOnly), wait-spec.EngineStartWait))
	err := door.Await(ctx, by)
	if !errors.Is(err, spec.ErrEngineDown) {
		return unitAnswer(label, err)
	}
	late := fmt.Sprintf("%s was started, and the Engine did not answer within %s", label, wait)
	if job, unread := launchd().State(ctx, label); unread != nil || !job.Installed || job.PID == 0 && restart.Off {
		return fmt.Errorf("%s: %w", late, err)
	}
	return fmt.Errorf("%s. Its login service still holds it and may start it yet, so start nothing: %s %s says when it is up (%w)",
		late, names.Tool, names.EngineStatus, spec.ErrEngineRestarting)
}

// unitAnswer is err, what an Engine that label's unit started answered, by
// its unit's name; nil for one that is up.
func unitAnswer(label string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s was started, and the Engine could not be read: %w", label, err)
}
