package cmd

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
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
	working, unread, queued, off := 1, 1, 2, 3
	w := tui.World{Fleets: []tui.Fleet{{Name: "acme"}, {Name: "shop"}, {Name: "tidy", Why: "no roster"}}}
	fill(&w, api.Home{
		Projects: []api.ProjectSummary{{Name: "acme", Total: 3, Running: 1, NeedsYou: 1, Unread: &unread, Queued: &queued, Off: &off, Working: &working}, {Name: "shop", Total: 4}, {Name: "tidy"}},
		NeedsYou: []api.NeedsYou{
			{Project: "acme", Agent: "hub", Kind: "question", What: "waiting on an answer"},
			{Title: "pid 41", Kind: "stalled", Headline: "its tests job has stalled", What: "No CPU time for 14 minutes."},
			{Project: "acme", Agent: "builder-2", Kind: "guard at its limit", What: "the cap is full"},
		},
	})
	if f := w.Fleets[0]; !f.Read || f.Running != 1 || f.NeedsYou != 1 || f.Agents != 3 || f.Unread != 1 || f.Queued != 2 || f.Off != 3 || f.Blocked != 1 {
		t.Errorf("acme, read, is %+v", f)
	}
	if f := w.Fleets[1]; f.Read || f.Why == "" {
		t.Errorf("shop, none of whose agents was read, is %+v, not unread with why", f)
	}
	if f := w.Fleets[2]; f.Read || f.Why != "no roster" {
		t.Errorf("tidy, with no roster, is %+v, not unread for its own reason", f)
	}
	want := []tui.Need{{Fleet: "acme", Agent: "hub", Reason: "waiting on an answer: answer in its session", Verb: tui.VerbAnswer}, {Fleet: "this computer", Agent: "pid 41", Reason: "its tests job has stalled: nudge it or look"}, {Fleet: "acme", Agent: "builder-2", Reason: "the cap is full", Verb: tui.VerbStart}}
	if !slices.Equal(w.Needs, want) {
		t.Errorf("the needs are %+v, not %+v", w.Needs, want)
	}
}

// Why a roster was not read fits its fleet's row: the file without its folder, the
// line that breaks it without the rest, and any other reason whole.
//
// What it costs when this fails: a path fills the row and the reason is cut off.
func TestTheAppSaysWhyARosterWasNotReadShort(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("src", "broken")
	file := filepath.Join(dir, "skein.toml")
	for why, want := range map[string]string{
		file + ":3: cap: a string given for an integer":            "skein.toml line 3 doesn't read",
		filepath.ToSlash(file) + ":3: expected a value":            "skein.toml line 3 doesn't read",
		filepath.Join(dir, "agents", "hub.toml") + ":4: not a key": filepath.Join("agents", "hub.toml") + " line 4 doesn't read",
		file + " is not there any more":                            "skein.toml is not there any more",
		file + " names the project shop now":                       "skein.toml names the project shop now",
	} {
		if got := rosterWhy(file, why); got != want {
			t.Errorf("%q is said as %q, not %q", why, got, want)
		}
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
