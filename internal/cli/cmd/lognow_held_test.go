package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A worker that runs a writer holds the NOW lines handed to it and says
// so, writing none of them itself, and the writer's turn puts the seats'
// lines on the day's log in one commit, in the door's order.
//
// What it costs when this fails: each seat's NOW line is a commit of its
// own, about 7,000 of the forge's calls a day for one fleet.
func TestAWorkerWithAWriterHoldsTheLinesHandedToIt(t *testing.T) { //nolint:paralleltest // serial: the worker's Command is the package's
	p := newProject(t, logNowRoster)
	dryRun(t, false)
	swap(t, &logNowClock, func() time.Time { return time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC) })
	f := &runlog.FakeForge{}
	swap(t, &logNowForge, func() spec.Forge { return f })
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	r := nowRuns(fl, "", "")
	r.Every = time.Hour // the test's own turn, below
	defer nowline.Writing(t.Context(), f, r, t.Logf)()
	ctx := nowline.Holding(t.Context(), f, r)
	for _, seat := range []struct{ who, text string }{{"builder", "picked up the fix"}, {"builder-2", "PR next"}} {
		var got spec.EngineApplied
		out, _ := capture(t, func() int {
			got = doCommand(ctx, p.file, spec.EngineCommand{Fleet: "acme", Command: logNowCommand, Caller: seat.who,
				Plan: nowline.Digest(seat.who, seat.text), Args: map[string]string{argText: seat.text}})
			return 0
		})
		if got.Code != 0 || !strings.Contains(out, "held for acme/hq") {
			t.Fatalf("%s's line: %+v\n%s", seat.who, got, out)
		}
	}
	if f.Puts != 0 {
		t.Fatalf("%d writes before the writer's turn, want none", f.Puts)
	}
	if n, err := nowline.Flush(t.Context(), f, r); err != nil || n != 2 || f.Puts != 1 {
		t.Fatalf("the writer's turn: %d lines, %v, in %d commits; want 2 in 1", n, err, f.Puts)
	}
	if got, want := f.Text("docs/runs/2026-12-09.md"), "NOW (builder): 03:07Z picked up the fix\nNOW (builder-2): 03:07Z PR next\n"; got != want {
		t.Errorf("the log reads %q, want %q", got, want)
	}
}

// A line handed to a worker whose writes fail says it is held and not
// written, since when and why; the finding goes to the lead of whose line
// waits.
//
// What it costs when this fails: a seat reads "held" and goes on, and its
// lead never learns the run log takes no line.
func TestALineHeldWhileTheWritesFailSaysSoAndItsLeadIsTold(t *testing.T) { //nolint:paralleltest // serial: the worker's Command is the package's
	p := newProject(t, strings.Replace(logNowRoster, `worktree = "builder-2"`, "worktree = \"builder-2\"\nreports_to = \"builder\"", 1))
	dryRun(t, false)
	f := &runlog.FakeForge{}
	swap(t, &logNowForge, func() spec.Forge { return f })
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	r := nowRuns(fl, "", "")
	r.Every = time.Hour
	defer nowline.Writing(t.Context(), f, r, t.Logf)()
	ctx := nowline.Holding(t.Context(), f, r)
	since := time.Date(2026, 12, 9, 3, 4, 0, 0, time.UTC)
	if _, err := r.Kept.Failed(since, "HTTP 403"); err != nil {
		t.Fatal(err)
	}
	out, _ := capture(t, func() int {
		return doCommand(ctx, p.file, spec.EngineCommand{Fleet: "acme", Command: logNowCommand, Caller: "builder-2",
			Plan: nowline.Digest("builder-2", "PR next"), Args: map[string]string{argText: "PR next"}}).Code
	})
	says(t, "a line while the writes fail", out, "held, not written", "03:04Z", "HTTP 403")

	capture(t, func() int {
		if err := runlogStuck(fl)(t.Context(), []string{"builder-2"}, since, "HTTP 403"); err != nil {
			t.Error(err)
		}
		return 0
	})
	rows, err := engineNotices(envDirs(t).State).OpenNotices(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].To != "builder" || !strings.HasPrefix(rows[0].Ask, "runlog|not written|") {
		t.Errorf("told %+v, want one notice to builder", rows)
	}
}
