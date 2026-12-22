package loop

// The fault a test plants in one fleet's loop, to show that it ends alone.

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/step"
)

// PlantedFaultEnv names, for a test, a fleet and the fault planted in its
// loop: "<fleet>=panic" or "<fleet>=hang".
const PlantedFaultEnv = "SKEIN_ENGINE_LOOP_FAULT"

// PlantedFault is the fault value, PlantedFaultEnv's, plants in fleet's
// round, nil for none. A round calls it with its step's context: "panic"
// panics in a goroutine of the step, and "hang" never returns, whatever it
// is told.
func PlantedFault(value, fleet string) (func(context.Context), error) {
	if value == "" {
		return nil, nil
	}
	name, fault, _ := strings.Cut(value, "=")
	var plant func(context.Context)
	switch fault {
	case "panic":
		plant = func(ctx context.Context) {
			step.Go(ctx, func() { panic("a planted fault") }) //nolint:forbidigo // go.errors.3: the panic is what the test plants
			<-ctx.Done()                                      // the panic ends the step
		}
	case "hang":
		plant = func(context.Context) { select {} }
	}
	if name == "" || plant == nil {
		return nil, fmt.Errorf("%s=%q: want <fleet>=panic or <fleet>=hang", PlantedFaultEnv, value)
	}
	if name != fleet {
		return nil, nil
	}
	return plant, nil
}
