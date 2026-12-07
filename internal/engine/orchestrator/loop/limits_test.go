package loop_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: a Host holding a limit nobody set, or
// missing a machine cap of 0 and starting where nothing should.
func TestLimitsAreTheCountsThatAreSet(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	f := &formation.Formation{Cap: 6, Kinds: []formation.Kind{{Name: "builder", Max: 2}, {Name: "reviewer"}}}
	none := 0
	want := []spec.GivenLimit{{Name: "cap", Amount: 6, At: at}, {Name: "max.builder", Amount: 2, At: at}, {Name: "machine_cap", At: at}}
	if got := loop.Limits(f, &none, at); !reflect.DeepEqual(got, want) {
		t.Errorf("limits %+v, want %+v", got, want)
	}
	if got := loop.Limits(&formation.Formation{}, nil, at); got == nil || len(got) != 0 {
		t.Errorf("limits of none %#v, want an empty list, which replaces what was held", got)
	}
}
