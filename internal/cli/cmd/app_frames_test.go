package cmd

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/go-console/ui"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// frameHand is a person's app that runs nothing: what is open can be paused.
type frameHand struct{ open int }

func (h frameHand) Hold(context.Context, string, string) tui.Hold { return tui.Hold{} }
func (h frameHand) Pausable(context.Context, int) tui.Pausable    { return tui.Pausable{N: h.open} }
func (h frameHand) Run(context.Context, []string) tui.Did         { return tui.Did{} }

// frameDay is the clock of the page's frames.
func frameDay(h, m int) time.Time { return time.Date(2026, 12, 10, h, m, 0, 0, time.Local) }

// frameWorld is the page's machine, its four fleets, with acme's agents open.
func frameWorld(open int) tui.World {
	return tui.World{Version: "v0.5", Engine: tui.EngineUp, Counted: true, At: frameDay(12, 30), Fleets: []tui.Fleet{
		{Name: "acme", Here: true, Agents: 28, Running: open, Off: 28 - open, Read: true},
		{Name: "shop", Agents: 30, Off: 30, Read: true},
		{Name: "tidy", Agents: 43, Off: 43, Read: true},
		{Name: "docs", Agents: 49, Off: 49, Read: true},
	}}
}

// drawFrame is This computer over rows after keys, at the page's size.
func drawFrame(t *testing.T, open int, rows []tui.MacRow, keys ...string) string {
	t.Helper()
	w := frameWorld(open)
	m := tui.New(widgets.Look{Theme: ui.Contrast(), Dark: true}).
		Reading(t.Context(), func(context.Context, bool) tui.World { return w }).
		ReadingMac(func(context.Context) []tui.MacRow { return rows }).
		Acting(frameHand{open: open}).Showing(w)
	return uitest.Run(uitest.ModelScreen(m), 80, 24, append([]string{"m"}, keys...)...).Frame
}

// The Engine's page, its catching up, its stop with agents open and what it is
// busy with are the page's 7.4, 7.5, 7.7 and 7.8, from what the Engine answers.
//
// What it costs when this fails: a person can't tell an Engine that rests from
// one that broke, or stops it under agents whose every tool call then fails.
func TestTheEnginesPagesAreThePages(t *testing.T) {
	t.Parallel()
	now := frameDay(12, 30)
	off := false
	shopStopped := []spec.Keeping{{Fleet: "acme", State: spec.KeepingKept}, {Fleet: "shop", State: spec.KeepingHeld, Since: frameDay(13, 2), Ends: 5}}
	bothKept := []spec.Keeping{{Fleet: "acme", State: spec.KeepingKept}, {Fleet: "shop", State: spec.KeepingKept}}
	run := spec.EngineOwnRun{StartedAt: frameDay(12, 11), StartedBy: spec.EngineStartedByHand, Gap: &spec.EngineGap{From: frameDay(11, 45), To: frameDay(12, 11)}}
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	at := func(h, m int) *time.Time { v := frameDay(h, m); return &v }
	dur := func(d time.Duration) *time.Duration { return &d }
	waiting := 1204
	idle := []spec.JobState{{Name: "writer acme"}}
	busy := []spec.JobState{
		{Name: "intake acme", BusySince: ago(6 * time.Second), BusyWith: "31 writes in one transaction", LastUnit: dur(400 * time.Millisecond), Waiting: &waiting},
		{Name: "backup", LastAt: at(11, 2), LastUnit: dur(3 * time.Second)},
		{Name: "ledger", LastAt: at(12, 0), LastUnit: dur(time.Second)},
	}
	for _, c := range []struct {
		id    string
		open  int
		keep  []spec.Keeping
		waits eventsWaiting
		jobs  []spec.JobState
		keys  []string
	}{
		{"7.4", 6, shopStopped, eventsWaiting{}, idle, nil},
		{"7.5", 6, bothKept, eventsWaiting{n: 412, oldest: frameDay(11, 46)}, idle, nil},
		{"7.7", 6, shopStopped, eventsWaiting{}, idle, []string{"down", "down", "down", "down", "down", "enter"}},
		{"7.8", 6, shopStopped, eventsWaiting{}, busy, []string{"down", "down", "enter"}},
	} {
		got, err := engine.Look(t.Context(), lookedEngine{run: run, keep: c.keep, jobs: spec.EngineJobs{Jobs: c.jobs}}, func() time.Time { return now })
		if err != nil {
			t.Fatal(err)
		}
		got.AtLogin = &off
		row := tui.MacRow{Name: "Engine", Text: engineWords(got, now), Page: enginePage(got, c.waits, &tui.MacPage{}, now)}
		f := drawFrame(t, c.open, []tui.MacRow{row}, append([]string{"enter"}, c.keys...)...)
		pageframe.Same(t, c.id, f)
		uitest.Golden(t, "frame-"+c.id+"-80", f)
	}
}
