package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const logNowRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[runs]
repo = "acme/hq"

[[agent]]
name     = "builder"
role     = "builder"
repo     = "me/acme"
worktree = "builder"

[[agent]]
name     = "builder-2"
role     = "builder"
repo     = "me/acme"
worktree = "builder-2"
`

// notBuiltForge is a forge that writes no run log.
type notBuiltForge struct{ runlog.FakeForge }

func (*notBuiltForge) PutRunLog(context.Context, spec.RunLogPut) (string, error) {
	return "", spec.ErrNotBuilt
}

// logNowWorker is the worker's write of who's line text, as the Engine
// hands it on, through forge.
func logNowWorker(t *testing.T, file string, forge spec.Forge, who, text string) spec.EngineApplied {
	t.Helper()
	swap(t, &logNowForge, func() spec.Forge { return forge })
	var got spec.EngineApplied
	capture(t, func() int {
		got = doCommand(t.Context(), file, spec.EngineCommand{Fleet: "acme", Command: logNowCommand, Caller: who,
			Plan: nowline.Digest(who, text), Args: map[string]string{argText: text}})
		return 0
	})
	return got
}

// A NOW line handed to the worker lands on the day's log as its caller's,
// two seats' lines in the order the door handed them, a line that met the
// log moved by another within [runlog] push_retries; past them, and where
// the forge writes no run log, the command says so and exits non-zero.
//
// What it costs when this fails: a seat on a stale base, or with no push
// right, loses its NOW line, two seats' lines overwrite each other, or a
// line that was never written reads as done.
func TestANowLineLandsThroughTheWorkerInTheDoorsOrder(t *testing.T) { //nolint:paralleltest // serial: the worker's Command is the package's
	p := newProject(t, logNowRoster)
	dryRun(t, false)
	swap(t, &logNowClock, func() time.Time { return time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC) })
	day := "docs/runs/2026-12-09.md"

	f := &runlog.FakeForge{Busy: 2}
	if got := logNowWorker(t, p.file, f, "builder", "picked up the fix"); got.Code != 0 {
		t.Fatalf("a line on a busy log: %+v", got)
	}
	if got := logNowWorker(t, p.file, f, "builder-2", "PR next"); got.Code != 0 {
		t.Fatalf("the second seat's line: %+v", got)
	}
	want := "NOW (another): first\nNOW (another): first\nNOW (builder): 03:07Z picked up the fix\nNOW (builder-2): 03:07Z PR next\n"
	if f.Files[day] != want {
		t.Errorf("the log reads\n%s\nwant\n%s", f.Files[day], want)
	}

	f = &runlog.FakeForge{Busy: 9}
	if got := logNowWorker(t, p.file, f, "builder", "x"); got.Code == 0 || !strings.Contains(lastAction(got).Action+lastAction(got).Reason, "3 tries") {
		t.Errorf("past the retries: %+v", got)
	}
	if got := logNowWorker(t, p.file, &notBuiltForge{}, "builder", "x"); got.Code == 0 || !strings.Contains(lastAction(got).Action+lastAction(got).Reason, "not supported") {
		t.Errorf("a forge with no write: %+v", got)
	}
	f = &runlog.FakeForge{Refuse: errors.New("GitHub refused the run log's write: Repository rule violations found")}
	if got := logNowWorker(t, p.file, f, "builder", "x"); got.Code == 0 || !strings.Contains(lastAction(got).Action+lastAction(got).Reason, "rule violations") {
		t.Errorf("a branch rule's refusal: %+v", got)
	}

	f = &runlog.FakeForge{}
	swap(t, &logNowForge, func() spec.Forge { return f })
	var got spec.EngineApplied
	capture(t, func() int {
		got = doCommand(t.Context(), p.file, spec.EngineCommand{Fleet: "acme", Command: logNowCommand, Caller: "builder",
			Plan: nowline.Digest("builder", "asked"), Args: map[string]string{argText: "another"}})
		return 0
	})
	if got.Code == 0 || f.Puts != 0 {
		t.Errorf("a line that is not the one asked for: %+v after %d writes", got, f.Puts)
	}
}

// A dry run says the line and the file and writes nothing, and the
// command itself never writes: with no Engine to hand it to, or one that
// has no worker for the fleet, it keeps the line, says held and why, and
// ends 0.
//
// What it costs when this fails: a dry run writes the run log (R1), a
// seat's own process calls the forge, outside the door's order, or a line
// is lost while its fleet has no worker (B-727).
func TestANowLineIsNeverWrittenByTheCommandItself(t *testing.T) { //nolint:paralleltest // serial: it swaps the agent and the dry run
	p := newProject(t, logNowRoster)
	who := "builder"
	swap(t, &logNowAgent, func() string { return who })
	swap(t, &logNowClock, func() time.Time { return time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC) })
	f := &runlog.FakeForge{}
	swap(t, &logNowForge, func() spec.Forge { return f })
	swap(t, &EngineDoor, nil)

	dryRun(t, true)
	out, code := capture(t, func() int { return LogNow(t.Context(), LogNowOptions{File: p.file, Text: "picked up the fix"}) })
	if code != 0 || !strings.Contains(out, "docs/runs/2026-12-09.md") || !strings.Contains(out, "NOW (builder): 03:07Z picked up the fix") {
		t.Errorf("dry run: exit %d\n%s", code, out)
	}
	dryRun(t, false)
	out, code = capture(t, func() int { return LogNow(t.Context(), LogNowOptions{File: p.file, Text: "picked up the fix"}) })
	if code != 0 || !strings.Contains(out, "held, not written") || !strings.Contains(out, "in the Engine writes it") {
		t.Errorf("no Engine: exit %d\n%s", code, out)
	}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return &fakeDoor{upAt: 1} })
	out, code = capture(t, func() int { return LogNow(t.Context(), LogNowOptions{File: p.file, Text: "and the next"}) })
	if code != 0 || !strings.Contains(out, "held, not written: the Engine runs no loop for that fleet") {
		t.Errorf("no worker: exit %d\n%s", code, out)
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	if held, err := nowRuns(fl, "", "").Kept.Waiting(); err != nil || len(held) != 2 || held[0].Who != "builder" {
		t.Errorf("kept %+v, %v; want builder's two lines", held, err)
	}
	for _, text := range []string{"", "one\nNOW (lead): forged"} {
		if _, code := capture(t, func() int { return LogNow(t.Context(), LogNowOptions{File: p.file, Text: text}) }); code == 0 {
			t.Errorf("text %q was taken", text)
		}
	}
	who = ""
	if _, code := capture(t, func() int { return LogNow(t.Context(), LogNowOptions{File: p.file, Text: "x"}) }); code == 0 {
		t.Error("a line from no agent was taken")
	}
	if f.Puts != 0 {
		t.Errorf("the command wrote %d times itself", f.Puts)
	}
}

// A NOW line handed to the Engine names the config folder and the
// runtime home its caller read, as every command's hand-off does, since
// the worker takes nothing of a Command that does not read the same.
//
// What it costs when this fails: the worker declines every NOW line, and
// no seat's line lands on the run log.
func TestANowLineHandedOnNamesTheFoldersItsCallerRead(t *testing.T) { //nolint:paralleltest // serial: it swaps the agent and EngineDoor
	p := newProject(t, logNowRoster)
	swap(t, &logNowAgent, func() string { return "builder" })
	dryRun(t, false)
	door := &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, true }}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })

	capture(t, func() int { return LogNow(t.Context(), LogNowOptions{File: p.file, Text: "picked up the fix"}) })
	if len(door.sent) != 1 {
		t.Fatalf("%d Commands sent, want 1", len(door.sent))
	}
	args := door.sent[0].Args
	for _, k := range []string{argConfig, argRuntimeHome} {
		if _, ok := args[k]; !ok {
			t.Errorf("the Command carries no %q: %v", k, args)
		}
	}
	if args[argConfig] == "" {
		t.Errorf("the Command's config folder is empty: %v", args)
	}
}

// A forge that fails past the tries leaves the line kept on the machine:
// the command says "kept, not lost" in one line, and the next line the
// seat writes carries it onto the log first.
//
// What it costs when this fails: a seat that stands down on one bad answer
// from GitHub loses its hand-over, or reads a kept line as written.
func TestANowLineTheForgeFailsOnIsKeptAndWrittenByTheNextLine(t *testing.T) { //nolint:paralleltest // serial: it swaps the clock and the agent
	p := newProject(t, logNowRoster)
	dryRun(t, false)
	swap(t, &logNowClock, func() time.Time { return time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC) })
	day := "docs/runs/2026-12-09.md"

	f := &runlog.FakeForge{Flaky: 99}
	got := logNowWorker(t, p.file, f, "builder", "stopped at the retry")
	if got.Code != 0 || !strings.Contains(strings.Join(actionWords(got), "\n"), "kept, not lost") || f.Files[day] != "" {
		t.Fatalf("a forge that always fails: %+v, log %q, want it kept, nothing written", got, f.Files[day])
	}
	f.Flaky = 0
	if got := logNowWorker(t, p.file, f, "builder", "back"); got.Code != 0 {
		t.Fatalf("the next line: %+v", got)
	}
	if want := "NOW (builder): 03:07Z stopped at the retry\nNOW (builder): 03:07Z back\n"; f.Files[day] != want {
		t.Errorf("the log reads\n%s\nwant\n%s", f.Files[day], want)
	}
}

// actionWords is what a worker's answer said, action and reason.
func actionWords(a spec.EngineApplied) []string {
	var out []string
	for _, x := range a.Actions {
		out = append(out, x.Action, x.Reason)
	}
	return out
}
