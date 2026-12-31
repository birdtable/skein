package cmd

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/prune"
)

// The Disk page offers to keep everything first, a delete only for a fleet
// whose plan was read whole, and says why each kept folder stays.
func TestTheDiskPageListsWhatPruneWould(t *testing.T) {
	t.Parallel()
	got := prunePage([]fleetPrune{
		{name: "acme", file: "a/skein.toml", items: []prune.Item{
			{Path: "old", Bytes: 1 << 30, Delete: true, Why: "old scratch"},
			{Path: "live", Why: "the agent runs"},
		}},
		{name: "tidy", file: "t/skein.toml", items: []prune.Item{{Path: "cut", Delete: true}}, err: errors.New("it took too long")},
	}, strings.ToUpper)
	if !got[0].Keep || !slices.Equal(got[1].Run, []string{"prune", "--yes", "--file", "a/skein.toml"}) || got[2].Run != nil {
		t.Fatalf("the choices: %+v", got[:3])
	}
	var all strings.Builder
	for _, l := range got {
		all.WriteString(l.Text + "\n")
	}
	for _, want := range []string{"keep LIVE  the agent runs", "delete OLD", "unread: it took too long"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("no %q in:\n%s", want, all.String())
		}
	}
}
