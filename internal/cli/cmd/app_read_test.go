package cmd

import (
	"errors"
	"fmt"
	"testing"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// The app takes a fleet's counts only where its agents' states were read, and
// lists a need by its short headline, one of no fleet as this computer's.
//
// What it costs when this fails: a fleet nobody could read shows as nothing
// running (R5), or a paragraph takes the row a need has.
func TestTheAppTakesOnlyCountsThatWereRead(t *testing.T) {
	t.Parallel()
	working, unread := 1, 1
	w := tui.World{Fleets: []tui.Fleet{{Name: "acme"}, {Name: "shop"}, {Name: "tidy", Why: "no roster"}}}
	fill(&w, api.Home{
		Projects: []api.ProjectSummary{{Name: "acme", Total: 3, Running: 1, NeedsYou: 1, Unread: &unread, Working: &working}, {Name: "shop", Total: 4}, {Name: "tidy"}},
		NeedsYou: []api.NeedsYou{
			{Project: "acme", Agent: "hub", What: "waiting on an answer"},
			{Title: "pid 41", Headline: "its tests job has stalled", What: "No CPU time for 14 minutes."},
		},
	})
	if f := w.Fleets[0]; !f.Read || f.Running != 1 || f.NeedsYou != 1 || f.Agents != 3 || f.Unread != 1 {
		t.Errorf("acme, read, is %+v", f)
	}
	if f := w.Fleets[1]; f.Read || f.Why == "" {
		t.Errorf("shop, none of whose agents was read, is %+v, not unread with why", f)
	}
	if f := w.Fleets[2]; f.Read || f.Why != "no roster" {
		t.Errorf("tidy, with no roster, is %+v, not unread for its own reason", f)
	}
	want := []tui.Need{{Fleet: "acme", Agent: "hub", Reason: "waiting on an answer"}, {Fleet: "this computer", Agent: "pid 41", Reason: "its tests job has stalled"}}
	if len(w.Needs) != 2 || w.Needs[0] != want[0] || w.Needs[1] != want[1] {
		t.Errorf("the needs are %+v, not %+v", w.Needs, want)
	}
}

// Why the registry was not read is its cause, without the folder the error
// leads with.
func TestTheRegistrysCauseComesWithoutItsFolder(t *testing.T) {
	t.Parallel()
	if got := cause(fmt.Errorf("the registry under /state is not read: %w", errors.New("no answer"))); got != "no answer" {
		t.Errorf("the cause is %q", got)
	}
}
