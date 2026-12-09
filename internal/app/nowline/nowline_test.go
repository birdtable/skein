package nowline_test

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
)

// A line goes to its team's folder where the team's log for the day is
// there already, and to the run folder's own day file otherwise, which is
// the file a dry run names.
//
// What it costs when this fails: a team's seats split their day across two
// files, or a line lands where the team's lead does not read.
func TestALineGoesToItsTeamsLogWhereTheDayHasOne(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	r := nowline.Runs{Repo: "acme/hq", Folder: "docs/runs", Retries: 2, Budget: time.Minute}
	if got := nowline.Plan(r, nowline.Ask{Who: "builder", Text: "picked up the fix", At: at}); got != (nowline.Line{Repo: "acme/hq", File: "docs/runs/2026-12-09.md", Text: "NOW (builder): 03:07Z picked up the fix"}) {
		t.Errorf("plan %+v", got)
	}
	forge := &runlog.FakeForge{Files: map[string]string{"docs/runs/shop/2026-12-09.md": "NOW (hub): first\n"}}
	for _, c := range []struct{ team, file string }{
		{"shop", "docs/runs/shop/2026-12-09.md"},
		{"view", "docs/runs/2026-12-09.md"},
		{"", "docs/runs/2026-12-09.md"},
	} {
		l, commit, err := nowline.Write(t.Context(), forge, r, nowline.Ask{Team: c.team, Who: "builder", Text: "x", At: at})
		if err != nil || l.File != c.file || commit == "" {
			t.Errorf("team %q: %+v at %q, %v; want %s", c.team, l, commit, err, c.file)
		}
	}
	if forge.Files["docs/runs/shop/2026-12-09.md"] != "NOW (hub): first\nNOW (builder): 03:07Z x\n" {
		t.Errorf("the team's log reads %q", forge.Files["docs/runs/shop/2026-12-09.md"])
	}
}
