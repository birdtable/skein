package cmd

// The README's pictures of the app: its Fleets screen and one fleet's overview,
// on a dark ground and a light one, over a made-up machine at work.
// `task screens` draws them again.

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/tooling/screens"
)

// pictureHand is a person's app that runs nothing, and can take them into a
// session, so what waits on them offers it.
type pictureHand struct{ frameHand }

func (pictureHand) Enter(context.Context, string, string) tui.ExecCommand { return nil }

// pictureMaker offers New fleet and is never asked to make one.
type pictureMaker struct{ tui.FleetMaker }

func (pictureMaker) Dir() string          { return "~/src/acme" }
func (pictureMaker) Here() (string, bool) { return "acme", true }

// pictureWorld is the README's machine: acme at work with two agents that need
// a person, one agent of shop's that does, and two fleets at rest.
func pictureWorld() tui.World {
	at := frameDay(16, 20)
	ago := func(m int) *time.Time { t := at.Add(-time.Duration(m) * time.Minute); return &t }
	return tui.World{
		Engine: tui.EngineUp, Counted: true, At: at, Computer: tui.Computer{Account: "work at 34%", Disk: "212 GiB free"},
		Needs: []tui.Need{
			{Fleet: "acme", Agent: "hub", Reason: "asks: merge the checkout fix now?", Verb: tui.VerbAnswer, Since: ago(14)},
			{Fleet: "acme", Agent: "builder-3", Reason: "permission prompt", Verb: tui.VerbAnswer, Since: ago(6)},
			{Fleet: "shop", Agent: "lead", Reason: "asks: ship the release notes?", Verb: tui.VerbAnswer, Since: ago(3)},
		},
		Fleets: []tui.Fleet{
			{Name: "acme", Here: true, Agents: 12, Running: 5, NeedsYou: 2, Queued: 3, Off: 4, Read: true, Log: true, Keeps: tui.KeepsYes, Runs: []tui.AtWork{
				{Agent: "hub", State: "waiting"}, {Agent: "builder-3", State: "waiting"},
				{Agent: "shop-lead", State: "working", Since: ago(9)}, {Agent: "builder-2", State: "working", Since: ago(31)},
				{Agent: "reviewer", State: "idle", Since: ago(2)},
			}},
			{Name: "shop", Agents: 8, Running: 4, NeedsYou: 1, Off: 4, Read: true, Log: true, Keeps: tui.KeepsYes},
			{Name: "tidy", Agents: 6, Off: 6, Read: true},
			{Name: "docs", Agents: 3, Off: 3, Read: true},
		},
	}
}

// picture is the app over the README's machine, for a terminal whose ground is
// dark or light, on Fleets or on acme's overview.
func picture(t *testing.T, dark, overview bool) string {
	t.Helper()
	w, none := pictureWorld(), 0
	look := appLook()
	look.Dark, look.Plain = dark, false
	m := tui.New(look).
		Reading(t.Context(), func(context.Context, bool) tui.World { return w }).
		Making(pictureMaker{}).
		Listing([]tui.Command{{Name: "agent", Does: "every agent and its state"}}).
		Acting(pictureHand{frameHand{open: w.Fleets[0].Running}}).
		Looking(tui.Looks{Since: func(_ context.Context, fleet string) tui.Since {
			return tui.Since{Fleet: fleet, Looked: frameDay(15, 5), Read: w.At, Exited: []string{"builder-4"}}
		}}).
		Saving(func(context.Context, string) []tui.Work {
			var out []tui.Work
			for _, a := range w.Fleets[0].Runs {
				out = append(out, tui.Work{Agent: a.Agent, Dirty: &none, Unpushed: &none})
			}
			return out
		})
	if overview {
		m.OpenHere()
	}
	uitest.Run(uitest.ModelScreen(m.Showing(w)), 88, 24)
	return m.View()
}

// The README's pictures of the app are what the app draws now, on each ground.
//
// What it costs when this fails: the README shows an app a person won't meet
// when they type skein.
func TestTheREADMEsAppScreensAreWhatTheAppDraws(t *testing.T) { //nolint:paralleltest // serial: the look reads the run's own colour switch
	for _, dark := range []bool{true, false} {
		screens.KeepApp(t, "app-fleets", "skein", dark, picture(t, dark, false))
		screens.KeepApp(t, "app-overview", "skein", dark, picture(t, dark, true))
	}
}

var _ tui.Enterer = pictureHand{}
