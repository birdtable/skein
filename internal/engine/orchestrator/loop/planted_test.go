package loop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/step"
)

// A planted fault is of the one fleet it names: a panic in a goroutine of
// the round, or a round that does not end when told to. A value that names
// no fault is an error, never no fault.
//
// What it costs when this fails: the Engine's fault test plants nothing and
// passes, and one fleet's fault is not known to stay its own.
func TestAPlantedFaultIsOfTheOneFleetItNames(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"", "acme=panic", "acme=hang", "acme=hang:5s"} {
		if f, err := PlantedFault(value, "tidy"); f != nil || err != nil {
			t.Errorf("%q in tidy: %t, %v; want no fault", value, f != nil, err)
		}
	}
	for _, value := range []string{"acme", "acme=", "acme=stall", "=panic", "acme=hang:", "acme=hang:soon", "acme=hang:0s", "acme=panic:5s"} {
		if _, err := PlantedFault(value, "acme"); err == nil {
			t.Errorf("%q: no error", value)
		}
	}
	round := func(value string, l step.Limits) error {
		f, err := PlantedFault(value, "acme")
		if err != nil || f == nil {
			t.Fatalf("%q: %t, %v; want a fault", value, f != nil, err)
		}
		return step.Run(t.Context(), l, func(ctx context.Context) error { f(ctx); return nil })
	}
	if p, ok := errors.AsType[*step.Panic](round("acme=panic", step.Limits{})); !ok {
		t.Errorf("the planted panic ended its round with %v", p)
	}
	if err := round("acme=hang", step.Limits{Limit: 20 * time.Millisecond, Grace: 20 * time.Millisecond}); !errors.Is(err, step.ErrLeft) {
		t.Errorf("the planted hang ended its round with %v, want it left behind", err)
	}
}

// A planted hang's time is its own, and no other fault changes a limit.
//
// What it costs when this fails: a test's switch shortens the product's own
// limits, or the Engine's fault test waits minutes on them.
func TestAPlantedHangAloneNamesItsLimit(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]time.Duration{
		"acme=hang:5s": 5 * time.Second,
		"":             time.Minute, "acme=hang": time.Minute, "acme=panic": time.Minute,
		"acme=hang:soon": time.Minute, "acme=hang:-5s": time.Minute, "acme=panic:5s": time.Minute,
	} {
		if got := PlantedLimit(value, time.Minute); got != want {
			t.Errorf("%q: %s, want %s", value, got, want)
		}
	}
}
