package nowline_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// counted is a fake forge whose calls each ask first as GitHub's do
// (forgelimit.Ask), a read being reads of them and a write five; asked is
// how many started.
type counted struct {
	*runlog.FakeForge
	reads int
	asked int
}

func (c *counted) calls(ctx context.Context, n int) error {
	for range n {
		if err := forgelimit.Ask(ctx); err != nil {
			return err
		}
		c.asked++
	}
	return nil
}

func (c *counted) RunLog(ctx context.Context, repo, file, commit string) (spec.RunLogFile, error) {
	if err := c.calls(ctx, max(1, c.reads)); err != nil {
		return spec.RunLogFile{}, err
	}
	return c.FakeForge.RunLog(ctx, repo, file, commit)
}

func (c *counted) PutRunLog(ctx context.Context, p spec.RunLogPut) (string, error) {
	if err := c.calls(ctx, 5); err != nil {
		return "", err
	}
	return c.FakeForge.PutRunLog(ctx, p)
}

// used has r's hour hold n calls already.
func used(t *testing.T, r nowline.Runs, n int) {
	t.Helper()
	for range n {
		if ok, err := r.Kept.Spend(t.Context(), time.Now(), nowline.CallsMost); err != nil || !ok {
			t.Fatalf("a call is not counted: %v, %v", ok, err)
		}
	}
}

// total is how many calls r's hour holds.
func total(r nowline.Runs) (n int) {
	for _, c := range r.Kept.Spent(time.Now()) {
		n += c.N
	}
	return n
}

// heldFor has a line held for each of teams, in each of repos.
func heldFor(t *testing.T, r nowline.Runs, repos, teams []string) {
	t.Helper()
	for _, repo := range repos {
		r.Repo = repo
		for _, team := range teams {
			if _, err := nowline.Hold(r, nowline.Ask{Team: team, Who: "hub", Text: repo + team, At: time.Now()}, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// With calls left for one write and lines of two repos and three teams held,
// the looks for the teams' logs count too: the turn asks nothing until all
// of it fits, and every line stays held.
//
// What it costs when this fails: a fleet of several teams asks past its share
// each turn, and nothing refuses it.
func TestATurnThatDoesNotFitTheHourAsksNothing(t *testing.T) {
	t.Parallel()
	r := heldRuns(t, time.Hour)
	forge := &counted{FakeForge: &runlog.FakeForge{}}
	used(t, r, nowline.CallsMost-9)
	heldFor(t, r, []string{"acme/hq", "acme/site"}, []string{"shop", "ops", "web"})
	n, err := nowline.Flush(t.Context(), forge, r)
	if n != 0 || err == nil || !strings.Contains(err.Error(), "calls of GitHub an hour are used") {
		t.Fatalf("wrote %d lines, %v; want none, for the hour's calls", n, err)
	}
	if forge.asked != 0 {
		t.Errorf("the turn asked %d calls and wrote nothing", forge.asked)
	}
	if held, err := r.Kept.Waiting(); err != nil || len(held) != 6 {
		t.Errorf("%d lines held, %v; want all 6", len(held), err)
	}
}

// However many calls a read turns out to take, the hour's last is the last
// that starts: the write it cuts short leaves its lines held.
//
// What it costs when this fails: the cap holds only as long as the guess of
// what a write takes does.
func TestNoCallStartsPastTheHoursLast(t *testing.T) {
	t.Parallel()
	for _, was := range []int{0, 40, 60, 70, 75} {
		r := heldRuns(t, time.Hour)
		forge := &counted{FakeForge: &runlog.FakeForge{}, reads: 12}
		used(t, r, was)
		heldFor(t, r, []string{"acme/hq", "acme/site"}, []string{"shop", "ops"})
		n, err := nowline.Flush(t.Context(), forge, r)
		if err == nil {
			t.Fatalf("%d used: every line was written, so the hour was never full", was)
		}
		if got := was + forge.asked; got > nowline.CallsMost || total(r) != got {
			t.Errorf("%d used: %d calls started in the hour and %d are counted, of %d", was, got, total(r), nowline.CallsMost)
		}
		if held, herr := r.Kept.Waiting(); herr != nil || len(held)+n != 4 {
			t.Errorf("%d used: %d lines written and %d held, %v; want 4 in all", was, n, len(held), herr)
		}
	}
}

// A line written by itself, beside a worker's turn, counts with it: each
// sees the other's calls while both are under way.
//
// What it costs when this fails: two writers each take the whole hour.
func TestAWriteBesideATurnCountsWithIt(t *testing.T) {
	t.Parallel()
	r := heldRuns(t, time.Hour)
	used(t, r, 60)
	other := &counted{FakeForge: &runlog.FakeForge{}}
	forge := &counted{FakeForge: &runlog.FakeForge{}}
	var wrote sync.WaitGroup
	for _, f := range []*counted{forge, other} {
		wrote.Go(func() {
			for i := range 8 {
				_, _, err := nowline.Write(t.Context(), f, r, nowline.Ask{Who: "hub", Text: strings.Repeat("x", i+1), At: time.Now()})
				if err != nil && !errors.Is(err, nowline.ErrKept) {
					t.Error(err)
				}
			}
		})
	}
	wrote.Wait()
	if got := 60 + forge.asked + other.asked; got > nowline.CallsMost || total(r) != got {
		t.Errorf("%d calls started in the hour and %d are counted, of %d", got, total(r), nowline.CallsMost)
	}
}

// A line whose calls can't be counted is written all the same, once, and is
// not held to be written again; what could not be counted is said, once.
//
// What it costs when this fails: the fleet's count of its calls is short,
// and nobody can tell why the login's limit went.
func TestAWriteWhoseCallsAreNotCountedIsWrittenAndSaysSo(t *testing.T) {
	t.Parallel()
	r := heldRuns(t, time.Hour)
	if err := os.Mkdir(filepath.Join(r.Kept.Dir, "calls.lock"), 0o700); err != nil { // no lock is had there
		t.Fatal(err)
	}
	var said []string
	r.Say = func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }
	forge := &counted{FakeForge: &runlog.FakeForge{}}
	if _, commit, err := nowline.Write(t.Context(), forge, r, nowline.Ask{Who: "hub", Text: "x", At: time.Now()}); err != nil || commit == "" {
		t.Fatalf("the line is not written: %q, %v", commit, err)
	}
	if held, err := r.Kept.Waiting(); err != nil || len(held) != 0 || forge.Puts != 1 {
		t.Errorf("%d lines held, %v, and %d writes; want none held and one", len(held), err, forge.Puts)
	}
	if len(said) != 1 || !strings.Contains(said[0], "are not counted") {
		t.Errorf("it said %q, want once that its calls are not counted", said)
	}
}

// ends is a forge whose worker is gone at its first write.
type ends struct{ *counted }

func (e ends) PutRunLog(ctx context.Context, _ spec.RunLogPut) (string, error) {
	if err := e.calls(ctx, 2); err != nil {
		return "", err
	}
	runtime.Goexit()
	return "", nil
}

// A worker that is gone in the middle of a write leaves the calls it made
// counted.
//
// What it costs when this fails: a worker that is killed and started again
// takes a new hour's calls each time.
func TestAWriteCutShortLeavesItsCallsCounted(t *testing.T) {
	t.Parallel()
	r := heldRuns(t, time.Hour)
	forge := &counted{FakeForge: &runlog.FakeForge{}}
	heldFor(t, r, []string{"acme/hq"}, []string{""})
	var gone sync.WaitGroup
	gone.Go(func() {
		n, err := nowline.Flush(t.Context(), ends{forge}, r)
		t.Errorf("the turn came back: %d, %v", n, err)
	})
	gone.Wait()
	if forge.asked == 0 || total(r) != forge.asked {
		t.Errorf("%d calls started and %d are counted", forge.asked, total(r))
	}
}

// A fleet's writer asks at most CallsMost calls in an hour, counted across
// its restarts: a write that would pass that waits with its lines held, says
// from when it is written, and lands once the hour has room.
//
// What it costs when this fails: one busy fleet uses up the limit every
// agent on the login shares, and each of them is refused.
func TestTheRunLogKeepsToItsCallsAnHour(t *testing.T) {
	t.Parallel()
	r := heldRuns(t, time.Hour)
	forge := &counted{FakeForge: &runlog.FakeForge{}}
	now := time.Now()
	hold := func(text string) {
		t.Helper()
		if _, err := nowline.Hold(r, nowline.Ask{Who: "hub", Text: text, At: now}, ""); err != nil {
			t.Fatal(err)
		}
	}
	var full error
	for full == nil {
		hold("line " + time.Now().Format(time.RFC3339Nano))
		_, full = nowline.Flush(t.Context(), forge, r)
		if n := forge.asked; n > nowline.CallsMost {
			t.Fatalf("%d calls asked in the hour, and no write waited", n)
		}
	}
	if !strings.Contains(full.Error(), "calls of GitHub an hour are used") {
		t.Fatalf("the write failed otherwise: %v", full)
	}
	asked := forge.asked
	if _, _, err := nowline.Write(t.Context(), forge, r, nowline.Ask{Who: "hub", Text: "by itself", At: now}); !errors.Is(err, nowline.ErrKept) {
		t.Errorf("a line written at once in a full hour: %v, want it kept", err)
	}
	if n := forge.asked - asked; n != 0 {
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
func TestATurnReadsTheHeadOnceForEveryTeam(t *testing.T) {
	t.Parallel()
	r := heldRuns(t, time.Hour)
	forge := &counted{FakeForge: &runlog.FakeForge{Files: map[string]string{"docs/runs/2026-12-09.md": "NOW (hub): first\n"}}}
	at := time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)
	for _, team := range []string{"shop", "ops", "web"} {
		if _, err := nowline.Hold(r, nowline.Ask{Team: team, Who: team, Text: "x", At: at}, ""); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := nowline.Flush(t.Context(), forge, r); err != nil || n != 3 {
		t.Fatalf("wrote %d lines, %v; want 3", n, err)
	}
	// the head, a look for each team's log, the write and its read back
	if n := forge.asked; n != 1+3+5+1 {
		t.Errorf("the turn asked %d times, want 10", n)
	}
}
