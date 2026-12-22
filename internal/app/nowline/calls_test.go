package nowline_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// counted is a fake forge whose every read is one gh api call and every write
// five, as GitHub's are.
type counted struct{ *runlog.FakeForge }

func (c counted) RunLog(ctx context.Context, repo, file, commit string) (spec.RunLogFile, error) {
	runcost.Started("gh api")
	return c.FakeForge.RunLog(ctx, repo, file, commit)
}

func (c counted) PutRunLog(ctx context.Context, p spec.RunLogPut) (string, error) {
	for range 5 {
		runcost.Started("gh api")
	}
	return c.FakeForge.PutRunLog(ctx, p)
}

// A fleet's writer asks at most CallsMost calls in an hour, counted across
// its restarts: a write that would pass that waits with its lines held, says
// from when it is written, and lands once the hour has room.
//
// What it costs when this fails: one busy fleet uses up the limit every
// agent on the login shares, and each of them is refused.
func TestTheRunLogKeepsToItsCallsAnHour(t *testing.T) { //nolint:paralleltest // serial: the process's one count of its calls
	r := heldRuns(t, time.Hour)
	forge := counted{&runlog.FakeForge{}}
	now := time.Now()
	hold := func(text string) {
		t.Helper()
		if _, err := nowline.Hold(r, nowline.Ask{Who: "hub", Text: text, At: now}, ""); err != nil {
			t.Fatal(err)
		}
	}
	calls := func() int64 { return runcost.Read(nil).Starts["gh api"] }
	was := calls()
	var full error
	for full == nil {
		hold("line " + time.Now().Format(time.RFC3339Nano))
		_, full = nowline.Flush(t.Context(), forge, r)
		if n := calls() - was; n > nowline.CallsMost {
			t.Fatalf("%d calls asked in the hour, and no write waited", n)
		}
	}
	if !strings.Contains(full.Error(), "calls of GitHub an hour are used") {
		t.Fatalf("the write failed otherwise: %v", full)
	}
	asked := calls()
	if _, _, err := nowline.Write(t.Context(), forge, r, nowline.Ask{Who: "hub", Text: "by itself", At: now}); !errors.Is(err, nowline.ErrKept) {
		t.Errorf("a line written at once in a full hour: %v, want it kept", err)
	}
	if n := calls() - asked; n != 0 {
		t.Errorf("a full hour asked %d calls more", n)
	}
	if held, err := r.Kept.Waiting(); err != nil || len(held) != 2 {
		t.Fatalf("%d lines held, %v; want both", len(held), err)
	}
	later := r.Kept.Spent(now.Add(runlog.SpentOver + time.Minute))
	if len(later) != 0 {
		t.Errorf("an hour on, %d writes still count", len(later))
	}
}

// A turn with lines of several teams reads the repo's head once for all of
// them, and writes the day's own log over what it read there.
//
// What it costs when this fails: three calls more for each team, each turn.
func TestATurnReadsTheHeadOnceForEveryTeam(t *testing.T) { //nolint:paralleltest // serial: the process's one count of its calls
	r := heldRuns(t, time.Hour)
	forge := counted{&runlog.FakeForge{Files: map[string]string{"docs/runs/2026-12-09.md": "NOW (hub): first\n"}}}
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	for _, team := range []string{"shop", "ops", "web"} {
		if _, err := nowline.Hold(r, nowline.Ask{Team: team, Who: team, Text: "x", At: at}, ""); err != nil {
			t.Fatal(err)
		}
	}
	was := runcost.Read(nil).Starts["gh api"]
	if n, err := nowline.Flush(t.Context(), forge, r); err != nil || n != 3 {
		t.Fatalf("wrote %d lines, %v; want 3", n, err)
	}
	// the head, a look for each team's log, the write and its read back
	if n := runcost.Read(nil).Starts["gh api"] - was; n != 1+3+5+1 {
		t.Errorf("the turn asked %d times, want 10", n)
	}
}
