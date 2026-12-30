package process

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Engine told to end while something it waits for does not return ends
// all the same within its limit: it says what it waits for and nothing that
// has ended, keeps how it ended, writes every goroutine's stack and calls
// Abandon, once.
//
// What it costs when this fails: skein engine restart gives up on an Engine
// that ends minutes later, every tool call is refused meanwhile, and nothing
// says what held it.
func TestAnEndingEngineLeavesWhatDoesNotReturn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		held  func(c *Config, begun func(), let <-chan struct{})
		waits string
	}{
		{name: "a side job", waits: "the hooks' port", held: func(c *Config, begun func(), let <-chan struct{}) {
			c.HookPort = func(context.Context) func(context.Context, door.Decider) {
				return func(context.Context, door.Decider) { begun(); <-let }
			}
		}},
		{name: "a fleet's loop", waits: "the fleets' loops", held: func(c *Config, begun func(), let <-chan struct{}) {
			c.Workers = spec.Workers{
				Loop:  func(context.Context, spec.Fleet) error { begun(); <-let; return nil },
				Env:   func(spec.Fleet) []string { return nil },
				Every: time.Hour, Again: time.Hour, Grace: time.Minute,
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			let := make(chan struct{})
			release := sync.OnceFunc(func() { close(let) })
			t.Cleanup(release)
			begun := make(chan struct{})
			var (
				mu        sync.Mutex
				said      []string
				kept      []spec.EngineStop
				abandoned int
				log       bytes.Buffer // written before Abandon, read once Run has returned
			)
			c := Config{
				EndLimit: 300 * time.Millisecond, Log: &log,
				Say: func(format string, a ...any) {
					mu.Lock()
					defer mu.Unlock()
					said = append(said, fmt.Sprintf(format, a...))
				},
				Stopped: func(s spec.EngineStop) error {
					mu.Lock()
					defer mu.Unlock()
					if abandoned == 0 && s.Reason != "" {
						kept = append(kept, s)
					}
					return nil
				},
				Abandon: func(asked bool) {
					mu.Lock()
					abandoned++
					if !asked {
						said = append(said, "not asked for")
					}
					mu.Unlock()
					release() // the process would end here
				},
			}
			tc.held(&c, sync.OnceFunc(func() { close(begun) }), let)
			addr, stop := engine(t, c)
			owns(t, addr, "acme", roster(t, "skein.toml"))
			// Owning a fleet answers before its loop's goroutine has run, and an
			// end that comes first finds no loop to wait for.
			select {
			case <-begun:
			case <-time.After(20 * time.Second):
				t.Fatal("what was to hold the end had not begun after 20 s")
			}
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				_ = stop()
			}()
			select {
			case <-ended:
			case <-time.After(20 * time.Second):
				release()
				<-ended
				t.Fatal("the engine still waited 20 s after it was told to end")
			}
			mu.Lock()
			defer mu.Unlock()
			if abandoned != 1 {
				t.Errorf("abandoned %d times, want once", abandoned)
			}
			if want := "still waits for: " + tc.waits + ";"; !slices.ContainsFunc(said, func(l string) bool { return strings.Contains(l, want) }) {
				t.Errorf("it said %q, want %q", said, want)
			}
			if !strings.Contains(log.String(), "every goroutine's stack follows") || !strings.Contains(log.String(), "TestAnEndingEngineLeavesWhatDoesNotReturn") {
				t.Errorf("no stack names the job that held it:\n%.400s", log.String())
			}
			if len(kept) != 1 || kept[0].Reason != spec.EngineStopSignal || kept[0].Cut != tc.waits {
				t.Errorf("how it ended is kept as %+v, want once, as a signal's, cut at %s", kept, tc.waits)
			}
			if slices.Contains(said, "not asked for") {
				t.Error("the end a signal asked for was abandoned as one nobody asked for, and its login unit starts it again")
			}
		})
	}
}

// An end that needs no limit calls neither Abandon nor the log.
func TestAnEngineThatEndsInTimeIsNotAbandoned(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	abandoned := make(chan struct{}, 1)
	_, stop := engine(t, Config{EndLimit: time.Minute, Log: &log, Abandon: func(bool) { abandoned <- struct{}{} }})
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if len(abandoned) != 0 || log.Len() != 0 {
		t.Errorf("an end in time was abandoned (%d) or logged stacks: %.200s", len(abandoned), log.String())
	}
}
