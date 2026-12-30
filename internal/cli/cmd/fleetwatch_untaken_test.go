package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// An idle agent whose hook does not take a note is paused by the fleet's
// loop once deliveredWithin has passed since the round that nudged it, with
// no event and long before the next round is due, for the round after to
// resume it with the note.
//
// What it costs when this fails: a note to an idle agent waits for the next
// round the loop would make anyway, half a minute or an hour, or for good.
func TestALoopPausesAnIdleAgentThatLeavesItsNote(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	t.Cleanup(inbox.Register())
	swap(t, &watchGap, time.Hour)
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	dryRun(t, false)
	swap(t, &deliveredWithin, 50*time.Millisecond)
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	swap(t, &EngineStream, func(string) spec.EngineStream { return plantedStream{moves: make(chan spec.Moved)} })
	d := envDirs(t)
	for _, dir := range []string{d.State, d.Cache} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := ensurePlugin(d); err != nil {
		t.Fatal(err)
	}
	if err := inbox.Post(t.Context(), d, "acme", "builder", inbox.Note{ID: "send-1", At: fleetNow().UTC(), From: "hub", Text: "B-1 is yours"}); err != nil {
		t.Fatal(err)
	}
	aged(t, filepath.Dir(p.file), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("LOCALAPPDATA"))
	fl, code := openFleet(d, p.file)
	if fl == nil {
		t.Fatal(code)
	}
	cost := &engine.Rounds{Now: time.Now, CPU: func() (time.Duration, error) { return time.Second, nil }}
	out, _ := capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int)
		go func() { done <- watchMeasured(ctx, fl, cost) }()
		for end := time.Now().Add(20 * time.Second); len(cost.Last()) < 2 && time.Now().Before(end); {
			<-time.After(5 * time.Millisecond)
		}
		cancel()
		return <-done
	})
	if n := len(cost.Last()); n < 2 {
		t.Fatalf("%d rounds ran, want the one the untaken note starts\n%s", n, out)
	}
	if p.closes() != 1 {
		t.Errorf("the agent was closed %d times, want once\n%s", p.closes(), out)
	}
	h, err := holdsOf(d, "acme").ReadStopped()
	if err != nil || h["builder"].Reason != plan.Parked || h["builder"].By != plan.BySkein {
		t.Errorf("builder's hold is %+v, %v; want skein's pause, which a round resumes", h["builder"], err)
	}
	if got := heldTexts(t, "builder"); got != "B-1 is yours" {
		t.Errorf("builder holds %q, want the note kept for its resume", got)
	}
	if !strings.Contains(strings.Join(strings.Fields(out), " "), "for the notes its hook did not take") {
		t.Errorf("the loop does not say why it paused builder:\n%s", out)
	}
}

// Each nudge sets one timer, a count of notes that did not move sets none
// again, and an agent that holds nothing has none.
//
// What it costs when this fails: a note no session takes has the loop pause
// and resume its agent for as long as it is held, or an agent that took its
// notes is paused.
func TestANudgeIsTimedOnceAndForgottenOnceTaken(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &workerClocks{timers: loop.NewTimers(), nudges: nudgedAt{}}
		start := time.Now()
		c.nudged(map[string]int{}, map[string]int{"a1": 1}, start)
		first := c.timers.Next()
		if want := start.Add(deliveredWithin); !first.Equal(want) {
			t.Fatalf("the nudge's round is due at %s, want %s", first, want)
		}
		<-time.After(time.Second)
		c.nudged(map[string]int{"a1": 1}, map[string]int{"a1": 1}, time.Now())
		if got := c.timers.Next(); !got.Equal(first) {
			t.Errorf("the same notes moved the round to %s, want %s", got, first)
		}
		c.nudged(map[string]int{"a1": 1}, map[string]int{}, time.Now())
		if got := c.timers.Next(); !got.IsZero() || len(c.nudges) != 0 {
			t.Errorf("with its notes taken a round is due at %s, nudged %v", got, c.nudges)
		}
	})
}
