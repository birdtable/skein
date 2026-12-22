package worker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A round that ends within its limit keeps when it finished and ends
// nothing; one past it ends the process, every goroutine's stack in the
// log, naming the fleet, the round and the limit.
//
// What it costs when this fails: a fleet's worker hangs in a round and its
// agents are never started, stopped or told again, with nothing in its log.
func TestAHungRoundEndsTheWorkerWithItsStacks(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	synctest.Test(t, func(t *testing.T) {
		var log bytes.Buffer
		var hung []string
		h := func(w *bytes.Buffer) hang {
			return func(_ io.Writer, why string) { hung = append(hung, why); Stacks(w, why, "it ends") }
		}(&log)
		at := time.Now()
		arm := rounds(state, "acme", time.Minute, &log, h, func() time.Time { return at })
		done := arm("the floor timer")
		<-time.After(59 * time.Second)
		done()
		if got, err := os.ReadFile(filepath.Join(state, "acme", "last-round")); err != nil || string(got) != at.UTC().Format(time.RFC3339)+"\n" || len(hung) != 0 {
			t.Fatalf("a round in time: last %q, %v, hung %q", got, err, hung)
		}
		done = arm("changed: runs.jsonl")
		<-time.After(time.Minute + time.Second)
		done()
		synctest.Wait()
		if len(hung) != 1 || hung[0] != "acme's round (changed: runs.jsonl) ran past engine.round_limit, 1m0s" {
			t.Fatalf("hung %q", hung)
		}
		if !strings.Contains(log.String(), "every goroutine's stack follows") || !strings.Contains(log.String(), "goroutine ") {
			t.Errorf("the log holds no stacks: %s", log.String())
		}
	})
}

// A door that answers is checked again; one that does not answer within
// its limit, or answers an error, ends the Engine.
//
// What it costs when this fails: the Engine's socket stops answering, every
// hook refuses its tool call, and nothing starts it again.
func TestADoorThatDoesNotAnswerEndsTheEngine(t *testing.T) {
	t.Parallel()
	for name, up := range map[string]func(context.Context, <-chan struct{}) error{
		"hangs":   func(ctx context.Context, _ <-chan struct{}) error { <-ctx.Done(); return ctx.Err() },
		"ignores": func(_ context.Context, freed <-chan struct{}) error { <-freed; return nil },
		"refuses": func(context.Context, <-chan struct{}) error { return errors.New("connection refused") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				freed := make(chan struct{}) // the "ignores" check, let go as the test ends
				defer close(freed)
				calls := 0
				check := func(ctx context.Context) error {
					calls++
					if calls < 3 {
						return nil
					}
					return up(ctx, freed)
				}
				var mu sync.Mutex // the door's goroutine appends, the test reads
				var hung []string
				hungNow := func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(hung) }
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				ended := make(chan struct{})
				go func() {
					defer close(ended)
					door(ctx, 5*time.Second, time.Minute, check, nil, func(_ io.Writer, why string) { mu.Lock(); defer mu.Unlock(); hung = append(hung, why) })
				}()
				<-time.After(2*time.Minute + time.Second)
				if h := hungNow(); len(h) != 0 {
					t.Fatalf("hung after answers: %q", h)
				}
				<-time.After(time.Minute + 10*time.Second)
				<-ended
				if h := hungNow(); len(h) != 1 || !strings.HasPrefix(h[0], "the Engine's door did not answer its own check within engine.door_limit, 5s") {
					t.Errorf("hung %q", h)
				}
			})
		})
	}
}

// The last round's time reads back as Finished kept it, the zero time
// before any, and a file that does not hold a time is an error.
//
// What it costs when this fails: status shows no last round, or a wrong
// one, and a hung worker reads the same as a waiting one.
func TestTheLastRoundReadsBackAsItWasKept(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	if at, err := LastRound(state, "acme"); err != nil || !at.IsZero() {
		t.Fatalf("none yet: %v, %v", at, err)
	}
	when := time.Date(2026, 12, 9, 23, 45, 1, 0, time.UTC)
	if err := Finished(state, "acme", when); err != nil {
		t.Fatal(err)
	}
	if at, err := LastRound(state, "acme"); err != nil || !at.Equal(when) {
		t.Errorf("kept: %v, %v", at, err)
	}
	if err := os.WriteFile(filepath.Join(state, "acme", "last-round"), []byte("soon\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LastRound(state, "acme"); err == nil {
		t.Error("a file holding no time read as one")
	}
}

// watchdogEnd is the argument after -- that makes this test binary, re-run
// by TestTheWatchdogsEndExitsFailed, run the watchdog's own end.
const watchdogEnd = "watchdog-end"

// The watchdog's own end, not a test's hang: run in a child, it writes
// why and every goroutine's stack to its stream and exits with failed's
// code, which the Engine's unit starts again (internal/adapters/service's
// restart test holds the unit to any exit but 0).
//
// What it costs when this fails: a hung Engine or worker ends with 0, or
// with no stacks, so its unit leaves it down and nobody can say where it
// hung.
func TestTheWatchdogsEndExitsFailed(t *testing.T) {
	if slices.Contains(os.Args, watchdogEnd) {
		end(os.Stderr, "a test's hang") //nolint:forbidigo // the child's own stream, which the parent reads
		return
	}
	t.Parallel()
	c := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestTheWatchdogsEndExitsFailed$", "--", watchdogEnd) //nolint:gosec // this test's own binary
	c.Env = testkit.Clean(os.Environ())
	out, err := c.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != ending.Code(ending.Failed) || exit.ExitCode() == 0 {
		t.Fatalf("the watchdog's end exits %v, want failed's code %d:\n%s", err, ending.Code(ending.Failed), out)
	}
	if !strings.Contains(string(out), "a test's hang: every goroutine's stack follows") || !strings.Contains(string(out), "goroutine ") {
		t.Errorf("the watchdog's end wrote no stacks:\n%s", out)
	}
}
