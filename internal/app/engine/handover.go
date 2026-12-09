package engine

// A hand-over and a take, as the CLI says them: what it waits for before it
// hands a fleet to the Engine, and why down takes nothing off.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// DownRefusal is why down takes nothing off where the Engine's list could
// not be read err: with the Engine down nothing is taken off, so down fails
// closed, saying how to go on.
func DownRefusal(err error) string {
	if errors.Is(err, spec.ErrEngineDown) {
		return "the Engine is down: nothing taken off; run " + reasons.StartEngine() + ", then " + names.Expand(names.Tool+" {down}") + " again"
	}
	return fmt.Sprintf("could not read the Engine's list: %v", err)
}

// Answers is nil once the Engine of the state folder answers on its door,
// within spec.EngineStartWait, and why not where it does not: only an
// Engine that answers keeps its list, so a hand-over waits for it. A dry
// run, or a build with no door, waits for nothing.
func Answers(ctx context.Context, door func(state string) spec.EngineDoor, state string, dry bool) error {
	if dry || door == nil {
		return nil
	}
	if err := door(state).Await(ctx, time.Now().Add(spec.EngineStartWait)); err != nil {
		return fmt.Errorf("the Engine did not answer: %w. %s", err, reasons.StartIt())
	}
	return nil
}

// ListedOnceReady is Listed once ready is nil, where a dry run reads an
// Engine that is down as listing nothing: a dry run starts no Engine, and
// says what it would hand over all the same. ready is why the Engine is not
// there to hand f to, or nil.
func ListedOnceReady(ctx context.Context, list spec.FleetList, f spec.Fleet, dry bool, ready func() error) (bool, error) {
	if err := ready(); err != nil {
		return false, err
	}
	listed, err := Listed(ctx, list, f)
	if err != nil && dry && errors.Is(err, spec.ErrEngineDown) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("could not read its list: %w", err)
	}
	return listed, nil
}
