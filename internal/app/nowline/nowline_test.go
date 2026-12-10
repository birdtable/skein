package nowline_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/tooling/isolate"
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

// A line the forge fails on past its tries is kept on the machine, and the
// next write puts it on the log before its own, once; the first call says
// kept, not lost, and writes nothing.
//
// What it costs when this fails: a seat's hand-over line vanishes with one
// bad answer from GitHub, or lands twice, or after the line that follows.
func TestALineTheForgeWouldNotTakeIsKeptAndWrittenByTheNextCall(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	r := nowline.Runs{Repo: "acme/hq", Folder: "docs/runs", Retries: 2, Budget: time.Minute,
		Kept:  runlog.Kept{Dir: isolate.TempDir(t)},
		Pause: func(context.Context, time.Duration) error { return nil }}
	file := "docs/runs/2026-12-09.md"

	forge := &runlog.FakeForge{Flaky: 99}
	if _, commit, err := nowline.Write(t.Context(), forge, r, nowline.Ask{Who: "builder", Text: "first", At: at}); !errors.Is(err, nowline.ErrKept) || commit != "" {
		t.Fatalf("a forge that always fails: %q, %v, want it kept", commit, err)
	}
	if forge.Files[file] != "" {
		t.Errorf("the log reads %q, want nothing written", forge.Files[file])
	}

	forge.Flaky = 0
	if _, _, err := nowline.Write(t.Context(), forge, r, nowline.Ask{Who: "builder", Text: "second", At: at.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if want := "NOW (builder): 03:07Z first\nNOW (builder): 03:08Z second\n"; forge.Files[file] != want {
		t.Errorf("the log reads %q, want %q", forge.Files[file], want)
	}
	if left, _ := r.Kept.Waiting(); len(left) != 0 {
		t.Errorf("%d lines still kept after they were written", len(left))
	}

	// A forge that fails twice then answers writes the line once, nothing kept.
	forge = &runlog.FakeForge{Flaky: 2}
	if _, _, err := nowline.Write(t.Context(), forge, r, nowline.Ask{Who: "builder", Text: "third", At: at}); err != nil || forge.Files[file] != "NOW (builder): 03:07Z third\n" {
		t.Errorf("two failures then an answer: %v, log %q", err, forge.Files[file])
	}
}

// A text that opens with its own HH:MMZ keeps that time once; one without
// takes the time the line is written at.
//
// What it costs when this fails: the run log reads "NOW (x): 21:36Z 21:36Z
// ...", the time twice.
func TestATextWithItsOwnTimeIsNotGivenASecond(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	r := nowline.Runs{Repo: "acme/hq", Folder: "docs/runs"}
	for _, c := range []struct{ text, want string }{
		{"21:36Z picked up the fix", "NOW (b): 21:36Z picked up the fix"},
		{"picked up the fix", "NOW (b): 03:07Z picked up the fix"},
		{"21:36 picked up", "NOW (b): 03:07Z 21:36 picked up"},
		{"21:36Zebra", "NOW (b): 03:07Z 21:36Zebra"},
	} {
		if got := nowline.Plan(r, nowline.Ask{Who: "b", Text: c.text, At: at}).Text; got != c.want {
			t.Errorf("%q: got %q, want %q", c.text, got, c.want)
		}
	}
}
