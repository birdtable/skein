package cmd

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// A command that failed is said by the failure on stderr, not by the step
// stdout ends on, warnings beside it left out. A terminal that can't start the
// Engine is a plain no, with what to do; any other failed start of it may
// still come up, and stays unsure.
//
// What it costs when this fails: the Engine doesn't start, and the app shows
// a path and a step in place of the way out.
func TestTheAppSaysWhyACommandFailed(t *testing.T) {
	t.Parallel()
	const step = "  start      skein-engine.exe  the Engine, which does not answer and has no login service to start it\n"
	for name, c := range map[string]struct {
		out, errs string
		code      int
		want      tui.Did
	}{
		"no way out": {
			step, "warning: this run was not recorded whole yet\nerror: skein-engine does not answer, and could not be started: " + proc.NoWayOut + ", and the Engine could end with it\nwarning: it is kept\n",
			ending.Code(ending.NotReady),
			tui.Did{Says: "this terminal can't start it. Open a new one from the Start menu and run skein engine start."},
		},
		"no answer": {
			step, "error: skein-engine does not answer\n       within 10s\nwarning: it is kept\n", ending.Code(ending.NotReady),
			tui.Did{Unsure: true, Says: "skein-engine does not answer within 10s"},
		},
		"a warning alone": {"  refused    web-lead was not started\n", "warning: it is kept\n", ending.Code(ending.Refused), tui.Did{Says: "web-lead was not started"}},
		"it worked":       {"  done       the Engine is up\n", "error: an old one\n", 0, tui.Did{OK: true, Says: "the Engine is up"}},
	} {
		h := appHand{run: func(context.Context, []string, time.Duration) (string, string, int, error) {
			return c.out, c.errs, c.code, nil
		}}
		if got := h.Run(t.Context(), []string{"engine", "start", "--apply"}); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, not %+v", name, got, c.want)
		}
	}
}

// When the sizes were measured is said by the day, on the clock of the place
// the person is in, from the minute of the measure and not its day's start.
//
// What it costs when this fails: a size measured a minute ago reads as a day
// old, and a person doubts a page that is right.
func TestDataSaysTheDayItWasMeasured(t *testing.T) {
	t.Parallel()
	east := time.FixedZone("east", 3600)
	now := time.Date(2026, 12, 23, 0, 50, 0, 0, east)
	for want, at := range map[string]time.Time{
		"Measured today.":      now.Add(-time.Minute),
		"Measured yesterday.":  now.Add(-time.Hour),
		"Measured 3 days ago.": now.Add(-72 * time.Hour),
	} {
		if got := measuredOn(at.UTC(), now); got != want {
			t.Errorf("measured at %s it says %q, not %q", at, got, want)
		}
	}
	at := now.Add(-time.Minute).UTC()
	g := spec.GrowthOf([]spec.DatabaseSize{{Machine: "box", Database: "machine", Day: spec.SizeDay(at), MeasuredAt: at, Bytes: 9}})
	if len(g) != 1 || !g[0].At.Equal(at) {
		t.Errorf("the newest size is dated %+v, not the minute it was measured, %s", g, at)
	}
}
