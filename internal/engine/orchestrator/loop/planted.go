package loop

// The fault a test plants in one fleet's loop, to show that it ends alone.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/step"
)

// PlantedFaultEnv names, for a test, a fleet and the fault planted in its
// loop: "<fleet>=panic", "<fleet>=hang", or "<fleet>=hang:<time>", a hang
// given up after that time instead of the machine's (PlantedLimit).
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
	fault, after, timed := strings.Cut(fault, ":")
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
	if name == "" || plant == nil || timed && (fault != "hang" || within(after) == 0) {
		return nil, fmt.Errorf("%s=%q: want <fleet>=panic, <fleet>=hang or <fleet>=hang:<time>", PlantedFaultEnv, value)
	}
	if name != fleet {
		return nil, nil
	}
	return plant, nil
}

// PlantedLimit is the time value's planted hang names, and usual where value
// plants none or names no time. The hung fleet's round limit and its Engine's
// grace for a loop told to end are both it, so a test of a hang waits
// neither the least round_limit a machine takes nor the Engine's own grace.
func PlantedLimit(value string, usual time.Duration) time.Duration {
	_, fault, _ := strings.Cut(value, "=")
	if after, ok := strings.CutPrefix(fault, "hang:"); ok && within(after) > 0 {
		return within(after)
	}
	return usual
}

// within is the time s names, 0 for none above it.
func within(s string) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0
	}
	return max(d, 0)
}
