package journey

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// TestMain keeps the run's own SKEIN_ and GIT_ variables out of every
// child, and removes the binary the package built once it has run.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// focusDay is the example day: the operator's /skein:focus on the builder
// holds an agent's note to it, and once the focus's 30-minute window has
// passed, the next note goes through. Its steps after setup are two
// commands with an Advance between them; advance is how far the day moves.
func focusDay(advance time.Duration) []Step {
	focus := spool.Event{Project: "tidy", Agent: "builder", Kind: spool.TurnStart, Src: "hook",
		Data: map[string]any{"head": "/skein:focus"}}
	steps := []Step{
		Cmd("init", "--project", "tidy", "--repo", "me/tidy", "--apply").Exits(0),
		Do("the builder starts on demand", func(j *Journey) error {
			roster := filepath.Join(j.Dir, "skein.toml")
			b, err := os.ReadFile(roster)
			if err != nil {
				return err
			}
			return os.WriteFile(roster, []byte(strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)), 0o600)
		}),
		Do("the builder's worktree is pushed", func(j *Journey) error {
			clitest.Pushed(j.T(), filepath.Join(j.Data(), "tidy", "agents", "builder"))
			return nil
		}),
		Cmd("setup", "--apply").Exits(0),
		Cmd("add", "scout", "--kind", "builder", "--apply").Exits(0),
		Event(focus),
		Cmd("send", "builder", "63 is yours", "--apply").As("SKEIN_AGENT", "scout").
			Exits(0).Says("held: builder is with you since").Ledgers(`"action":"with-you"`),
	}
	if advance > 0 {
		steps = append(steps, Advance(advance))
	}
	return append(steps, Cmd("send", "builder", "64 is yours", "--apply").As("SKEIN_AGENT", "scout").
		Exits(0).Never("held:"))
}

// A journey plays a day on the built binary with its clock advanced: the
// note the focus held at the day's start goes through 31 minutes on, and
// the ledger holds the hold.
//
// What it costs when this fails: every journey built on the harness tests
// a day whose time never moves, or a step's failure names no step.
func TestAJourneyPlaysADayWithItsClockAdvanced(t *testing.T) {
	t.Parallel()
	j := New(t)
	j.Play(focusDay(31 * time.Minute)...)
}

// The day without its Advance: the second note lands inside the focus's
// window and is held, and the failure names the step's number and its
// command.
//
// What it costs when this fails: a journey that never moved its clock
// passes, or its failure leaves the reader to find the step.
func TestAFailingStepNamesItsNumberAndCommand(t *testing.T) {
	t.Parallel()
	j := New(t)
	steps := focusDay(0)
	err := j.play(steps)
	want := "step 8 (skein send builder 64 is yours --apply (SKEIN_AGENT=scout)): "
	if err == nil || !strings.HasPrefix(err.Error(), want) || !strings.Contains(err.Error(), `the output says "held:"`) {
		t.Fatalf("a day with no Advance: %v, want it to begin %q and name the held note", err, want)
	}
}

// An Event is stamped at the journey's now, the binary's time, in whole
// seconds, and lands in that day's spool file; the day's clock starts there.
//
// What it costs when this fails: an event stamped from somewhere else than
// the time the binary reads makes every time-dependent journey pass or fail
// by when it runs.
func TestAnEventIsStampedAtTheJourneysNow(t *testing.T) {
	t.Parallel()
	j := New(t)
	day := time.Date(2026, 10, 21, 9, 30, 15, 500_000_000, time.UTC)
	j.now = func() time.Time { return day }
	if err := j.play([]Step{Event(spool.Event{Project: "acme", Agent: "builder-2", Kind: spool.TurnStart, Src: "hook"})}); err != nil {
		t.Fatal(err)
	}
	want := day.Truncate(time.Second)
	if len(j.events) != 1 || !j.events[0].event.TS.Equal(want) {
		t.Fatalf("the event's time: %+v, want %s", j.events, want)
	}
	if path := spool.Day(filepath.Join(j.State(), "acme", "events"), want); j.events[0].path != path {
		t.Errorf("the event went to %s, want %s", j.events[0].path, path)
	}
	if !j.Clock.Equal(day) {
		t.Errorf("the day's clock starts at %s, want %s", j.Clock, day)
	}
}

// The journey TestAPartAfterAFailedOneIsSkipped watches, in a process of
// its own: its second part fails, which no passing test can do in its own.
func TestTheHelperRunsOnlyWhenRerun(t *testing.T) {
	t.Parallel()
	if _, child := testkit.Helper(); !child {
		return
	}
	ran := func(*Journey) error { return nil }
	j := New(t)
	j.Part("one", Do("made", ran))
	j.Part("two", Do("broken", func(*Journey) error { return os.ErrInvalid }))
	j.Part("three", Do("never reached", ran))
}

// Once a part of a journey has failed, the parts after it are skipped by
// name.
//
// What it costs when this fails: a part that ran on a half-made machine, or
// did not run at all, is counted as passed.
func TestAPartAfterAFailedOneIsSkipped(t *testing.T) {
	t.Parallel()
	// The child is a process of its own whose New starts a skein-engine. Its
	// programs are built here first, so the child's builds come from the
	// cache, and its deadline holds what a fresh process's start takes on a
	// cold runner, not a build of the cgo Engine beside this one's.
	enginetest.Beside(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	code, out, err := testkit.Rerun(ctx, 1<<20)
	if err != nil || code != 1 {
		t.Fatalf("the child: exit %d, %v:\n%s", code, err, out)
	}
	for _, want := range []string{"--- PASS: " + testkit.HelperTest + "/one", "--- FAIL: " + testkit.HelperTest + "/two", "--- SKIP: " + testkit.HelperTest + "/three"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the child did not report %q:\n%s", want, out)
		}
	}
}
