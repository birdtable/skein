package worker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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
			return func(_ io.Writer, why string) { hung = append(hung, why); Stacks(w, why) }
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
				var hung []string
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				ended := make(chan struct{})
				go func() {
					defer close(ended)
					door(ctx, 5*time.Second, time.Minute, check, nil, func(_ io.Writer, why string) { hung = append(hung, why) })
				}()
				<-time.After(2*time.Minute + time.Second)
				if len(hung) != 0 {
					t.Fatalf("hung after answers: %q", hung)
				}
				<-time.After(time.Minute + 10*time.Second)
				<-ended
				if len(hung) != 1 || !strings.HasPrefix(hung[0], "the Engine's door did not answer its own check within engine.door_limit, 5s") {
					t.Errorf("hung %q", hung)
				}
			})
		})
	}
}
