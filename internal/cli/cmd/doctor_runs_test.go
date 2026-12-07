package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// plantRuns appends n lines of action with reason to acme's runs.jsonl, spread
// over the agents given and dated minutes ago. The lines are the ones
// ledger.Append writes, in one write: an open and a close for each of
// thousands of lines took 27 to 51 s on a loaded Mac, past the push's 60 s.
func plantRuns(t *testing.T, n int, action, reason string, agents []string, ago time.Duration, now time.Time) {
	t.Helper()
	var buf []byte
	for i := range n {
		l := ledger.Line{Schema: ledger.Schema, At: now.Add(-ago).UTC(), Project: "acme", Action: action, Reason: reason, By: "watch"}
		if len(agents) > 0 {
			l.Agent = agents[i%len(agents)]
		}
		b, err := l.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		buf = append(append(buf, b...), '\n')
	}
	p, err := ledger.Path(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(buf); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// #417: runs.jsonl is where every close, start and watch round goes, and one
// that grows at ten lines a minute is a loop, not a fleet. Doctor says so,
// with the count of the last hour and what the lines were, by action and
// reason and by the agents that wrote most of them, so a loop is found by its
// first hour and not by a 21 MB file. A quiet watch (a line a round) and old
// lines say nothing, and it writes nothing.
//
// What it costs when this fails: 94,000 lines of one close pile up in four days
// and nothing says so until the report is slow.
func TestDoctorWarnsWhenRunsJsonlGrowsFasterThanAWatchWrites(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	ctx := context.Background()

	plantRuns(t, 5000, ledger.Closed, "closed: its process had exited; left down until skein start", []string{"old-1"}, 3*time.Hour, now)
	plantRuns(t, 60, ledger.Watch, "the floor timer", nil, 20*time.Minute, now)
	plantRuns(t, 5, ledger.Closed, "closed: stood down clean", []string{"hub"}, 10*time.Minute, now)
	if w := strings.Join(ReadDoctor(ctx, clock, p.file).Warnings, "\n"); strings.Contains(w, "runs.jsonl") {
		t.Errorf("a quiet watch and old lines are a warning:\n%s", w)
	}

	plantRuns(t, 700, ledger.Closed, "closed: its process had exited; left down until skein start", []string{"svc-0", "svc-1", "svc-2", "svc-3"}, 15*time.Minute, now)
	w := strings.Join(ReadDoctor(ctx, clock, p.file).Warnings, "\n")
	for _, want := range []string{
		"the ledger grew by 765 lines in the last hour",
		"700 × closed: closed: its process had exited; left down until skein start",
		"svc-0 175",
		"60 × watch: the floor timer",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("warnings lack %q:\n%s", want, w)
		}
	}
	if i, j := strings.Index(w, "700 × closed"), strings.Index(w, "60 × watch"); i < 0 || j < i {
		t.Errorf("the reasons are not the biggest first:\n%s", w)
	}
}

// The limit is the roster's: runs_warn_per_hour in skein.toml tunes it, the
// default is 600, and a negative number is refused where the roster loads. The
// reading is in --json always, below the limit as above it, with the limit
// that applied.
//
// What it costs when this fails: a fleet that writes a lot on purpose is
// warned every hour, or a loop in a quiet one is never.
func TestTheRunsLimitIsTheRostersAndTheReadingIsAlwaysInTheJSON(t *testing.T) {
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	ctx := context.Background()

	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	plantRuns(t, 90, ledger.Closed, "closed: stood down clean", []string{"hub", "builder"}, 5*time.Minute, now)
	r := ReadDoctor(ctx, clock, p.file)
	if r.Runs.LastHour != 90 || r.Runs.Limit != 600 || len(r.Runs.ByReason) != 1 || r.Runs.ByReason[0].N != 90 || r.Runs.ByReason[0].Action != ledger.Closed {
		t.Errorf("below the default limit: %+v", r.Runs)
	}
	if strings.Contains(strings.Join(r.Warnings, "\n"), "runs.jsonl") {
		t.Errorf("a warning below the limit: %v", r.Warnings)
	}

	low := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), "cap = 2\n", "cap = 2\nruns_warn_per_hour = 50\n", 1))
	plantRuns(t, 90, ledger.Closed, "closed: stood down clean", []string{"hub", "builder"}, 5*time.Minute, now)
	r = ReadDoctor(ctx, clock, low.file)
	w := strings.Join(r.Warnings, "\n")
	if r.Runs.Limit != 50 || !strings.Contains(w, "the ledger grew by 90 lines in the last hour") || !strings.Contains(w, "doctor warns above 50") || !strings.Contains(w, "(builder 45, hub 45)") {
		t.Errorf("a roster limit of 50: %+v\n%s", r.Runs, w)
	}

	high := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), "cap = 2\n", "cap = 2\nruns_warn_per_hour = 5000\n", 1))
	plantRuns(t, 800, ledger.Closed, "closed: its process had exited; left down until skein start", []string{"hub"}, 5*time.Minute, now)
	if r = ReadDoctor(ctx, clock, high.file); r.Runs.Limit != 5000 || r.Runs.LastHour != 800 || strings.Contains(strings.Join(r.Warnings, "\n"), "runs.jsonl") {
		t.Errorf("a roster limit of 5000: %+v, %v", r.Runs, r.Warnings)
	}

	bad := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), "cap = 2\n", "cap = 2\nruns_warn_per_hour = -3\n", 1))
	if r = ReadDoctor(ctx, clock, bad.file); r.Runs.LastHour != 0 || r.Runs.ByReason == nil {
		t.Errorf("a roster that does not load: %+v", r.Runs)
	}
	if _, code := capture(t, func() int { return Check(bad.file) }); code == 0 {
		t.Error("a negative runs_warn_per_hour loaded")
	}
}
