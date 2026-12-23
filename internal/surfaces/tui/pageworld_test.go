package tui

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/go-console/ui"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// pageWorld is the machine the design page's frames are drawn over, at rest:
// four fleets, acme this folder's. Each frame's test changes only what is its
// own.
func pageWorld() World {
	return World{Version: "v0.5", Engine: EngineUp, Counted: true, Computer: Computer{Account: "work at 10%", Disk: "664 GiB free"}, At: time.Date(2026, 12, 10, 12, 30, 0, 0, time.Local), Fleets: []Fleet{
		{Name: "acme", Dir: "~/src/acme", Here: true, Agents: 28, Off: 28, Read: true, Log: true, Warnings: []string{"skein.toml: 3 deny rules read the whole command line", "kinds/orchestrator.md: 13,214 characters; agents read the first 10,000"}, Settings: pageSettings()},
		{Name: "shop", Dir: "~/src/shop", Agents: 30, Off: 30, Read: true, Log: true, Warnings: []string{"a", "b", "c", "d", "e"}},
		{Name: "tidy", Dir: "~/src/tidy", Agents: 43, Off: 43, Read: true},
		{Name: "docs", Dir: "~/src/docs", Agents: 49, Off: 49, Read: true},
	}}
}

// pageSettings is acme's settings on the page: sound, with two warnings.
func pageSettings() SettingsRead {
	return SettingsRead{Sound: "skein.toml is sound: 28 agents, 5 teams, 10 kinds.", Warnings: []Warning{
		{
			Key: "skein.toml: 3 deny rules read the whole command line", At: "skein.toml:85", Says: "3 deny rules read the whole command line", Path: "/src/acme/skein.toml", Line: 85,
			Now: `deny = ["Bash(git push * --no-verify*)", …]`,
			Why: "These 3 rules read the whole command line, so a commit message that mentions --no-verify is refused too. A [rules] entry matches the flag on each command instead:",
			Fix: "[rules.git_push_no_verify]\ndeny = [\"Bash(git push * --no-verify *)\"]",
		},
		{
			Key: "kinds/orchestrator.md: 13,214 characters; agents read the first 10,000", At: "kinds/orchestrator.md", Says: "13,214 characters; agents read the first 10,000", Path: "/src/acme/kinds/orchestrator.md",
			Why: "13,214 characters; agents read the first 10,000",
		},
	}}
}

// pageBusy is pageWorld at work: six of acme's agents run and two of them need a
// person, as one of shop's does.
func pageBusy() World {
	w := pageWorld()
	ago := func(d time.Duration) *time.Time { t := w.At.Add(-d); return &t }
	acme, shop := &w.Fleets[0], &w.Fleets[1]
	acme.Running, acme.NeedsYou, acme.Queued, acme.Off, acme.Down = 6, 2, 10, 11, 1
	shop.Running, shop.NeedsYou, shop.Off = 4, 1, 26
	w.Needs = []Need{
		{Fleet: "acme", Agent: "hub", Reason: "asks: merge drain 51 now?", Verb: VerbAnswer, Since: ago(31 * time.Minute)},
		{Fleet: "acme", Agent: "web-builder", Reason: "stalled 25 min, no event", Verb: VerbOpen, Since: ago(25 * time.Minute)},
		{Fleet: "shop", Agent: "lead", Reason: "asks: ship the release notes?", Since: ago(11 * time.Minute)},
	}
	acme.DownNames, acme.Keeps = []string{"api-fixer-2"}, KeepsYes
	acme.Runs = []AtWork{
		{Agent: "hub", State: "waiting"}, {Agent: "web-builder", State: "working"},
		{Agent: "web-lead", State: "working", Since: ago(12 * time.Minute)}, {Agent: "ops-designer", State: "working", Since: ago(3 * time.Minute)},
		{Agent: "e2e", State: "idle", Since: ago(40 * time.Minute)}, {Agent: "steward", State: "idle", Since: ago(2 * time.Hour)},
	}
	return w
}

// pageLook is colour, as the page is drawn: a frame's golden is its words alone,
// and only a look with no colour marks the lit tab with brackets.
func pageLook() widgets.Look { return widgets.Look{Theme: ui.Contrast(), Dark: true} }

// pageDraws is m at the page's size after keys, its styling taken off.
func pageDraws(m *Model, keys ...string) string {
	return uitest.Run(uitest.ModelScreen(m), 80, 24, keys...).Frame
}

// What every screen shares is the page's: the brand line, the tabs, the title,
// and on Fleets the keys and the command.
//
// What it costs when this fails: every screen of the app differs from the agreed
// page in the same three lines.
func TestTheFrameIsThePages(t *testing.T) {
	t.Parallel()
	const tabs, title, keys, command = "tabs", "title", "keys", "command"
	for _, c := range []struct {
		id    string
		world World
		here  bool // skein was typed in acme's folder, whose overview it opens
		press []string
		only  []string
	}{
		{"1.1", pageWorld(), false, nil, []string{"brand", tabs, title, keys, command}},
		{"3.1", pageBusy(), false, nil, []string{"brand", tabs, title, keys, command}},
		{"5.1", pageWorld(), true, []string{"esc", "down"}, []string{"brand", tabs, title, keys, command}},
		{"2.1", World{Version: "v0.5", Engine: EngineUp, Counted: true}, false, nil, []string{"brand", tabs, title, keys, command}},
		{"1.2", pageWorld(), true, nil, []string{"brand", tabs, title, keys}},
		{"3.2", pageBusy(), true, nil, []string{"brand", tabs, title}},
		{"5.2", pageWorld(), true, []string{"right"}, []string{"brand", tabs, title}},
	} {
		m := New(pageLook()).Reading(t.Context(), func(context.Context, bool) World { return c.world }).
			Making(&fakeMaker{dir: "/work/shop"}).Acting(&recordingHand{})
		if c.here {
			m.OpenHere()
		}
		m.Showing(c.world)
		pageframe.Same(t, c.id, pageDraws(m, c.press...), c.only...)
	}
}

// Only the lit tab is told apart: by its style in colour, and by brackets where
// there is none.
//
// What it costs when this fails: a person acts on another fleet than the one
// they think is open.
func TestTheLitTabIsTold(t *testing.T) {
	t.Parallel()
	tabs := []widgets.Tab{{Name: "Fleets"}, {Name: "acme", Needs: 2}, {Name: "shop", On: true}}
	if got, want := widgets.TabBar(widgets.Look{Plain: true}, tabs, 2, 80), "  Fleets  │  acme  2  [shop] +2"; got != want {
		t.Errorf("without colour the tabs are %q, not %q", got, want)
	}
	lit := widgets.TabBar(pageLook(), tabs, 2, 80)
	tabs[2].On = false
	if lit == widgets.TabBar(pageLook(), tabs, 2, 80) {
		t.Error("in colour the lit tab looks like the others")
	}
}
