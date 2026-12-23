package process

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-socket/dial"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// tellStop stops the engine at addr as skein engine stop does: the machine's
// Command for the fleets it owns, and its answer taken.
func tellStop(t *testing.T, addr string) {
	t.Helper()
	var owned spec.EngineFleets
	if code := ask(t, addr, door.FleetsPath, "", &owned); code != http.StatusOK {
		t.Fatalf("the fleets owned: %d", code)
	}
	var q spec.EngineQueued
	body := fmt.Sprintf(`{"contract":%d,"command":%q,"plan":%q}`, spec.DoorVersion, spec.EngineCommandStop, spec.EngineMachinePlan(owned.Fleets))
	if code := ask(t, addr, door.ApplyPath, body, &q); code != http.StatusOK {
		t.Fatalf("the stop: %d", code)
	}
	var a spec.EngineApplied
	if code := ask(t, addr, door.AppliedPath+"/"+q.ID+"?wait=10s", "", &a); code != http.StatusOK || a.Code != 0 {
		t.Fatalf("the stop's answer: %d %+v", code, a)
	}
}

// waitHeader marks the wait for a Command, so the engine's door says when it
// holds it (Config.OwnCall).
const waitHeader = "Test-Waits"

// waitsForACommand asks the engine at addr for acme's next Command, as its
// worker does, and returns when the engine answers or cuts the second ask,
// which is marked with waitHeader, or ctx ends.
func waitsForACommand(ctx context.Context, addr string) {
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, addr)
	}}}
	get := func(kept bool) {
		path := fmt.Sprintf("%s?%s=acme&%s=%t&wait=%s", door.PendingPath, spec.EngineFleetQuery, spec.EngineKeptQuery, kept, spec.EngineWaitMost)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://engine"+path, http.NoBody)
		if err != nil {
			return
		}
		if kept {
			req.Header.Set(waitHeader, "yes")
		}
		if res, err := client.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
		}
	}
	get(false) // answered at once: the fleet is kept
	get(true)  // held open until there is a Command
}

// A person's stop tells the workers to end as it is taken, not once the door
// has closed: a worker's wait for its next Command is a call open at the
// door, which the door gives 5 seconds and then cuts. The stop is kept as a
// person's, not as a signal.
//
// What it costs when this fails: every skein engine stop takes 5 seconds
// before its workers hear of it, half of what it waits, and one whose worker
// takes the other half to end says the Engine did not stop.
func TestAPersonsStopEndsTheWorkersBeforeTheDoorCutsTheirCalls(t *testing.T) {
	t.Parallel()
	at, asking, first := make(chan string, 1), make(chan struct{}), make(chan string, 1)
	kept := make(chan spec.EngineStop, 1)
	addr, _ := engine(t, Config{
		// the door asks this of a call it has in hand, so a stop told after
		// it can't close the door before the wait has reached it
		OwnCall: func(h http.Header) bool {
			if h.Get(waitHeader) != "" {
				close(asking)
			}
			return false
		},
		Stopped: func(s spec.EngineStop) error {
			if s.Reason != "" {
				kept <- s
			}
			return nil
		},
		Workers: spec.Workers{
			Inside: func(ctx context.Context, _ spec.Fleet) error {
				call, hangUp := context.WithCancel(context.WithoutCancel(ctx))
				defer hangUp()
				cut := make(chan struct{})
				go func() {
					defer close(cut)
					waitsForACommand(call, <-at)
				}()
				<-ctx.Done()
				select {
				case <-cut: // the door gives a call 5 seconds, so one cut by now was given them first
					first <- "the door cut its call"
				case <-time.After(500 * time.Millisecond):
					first <- "it was told"
				}
				return nil
			},
			Env:   func(spec.Fleet) []string { return nil },
			Every: time.Hour, Again: time.Hour, Grace: 10 * time.Second,
		},
	})
	at <- addr
	owns(t, addr, "acme", roster(t, "skein.toml"))
	select {
	case <-asking:
	case <-time.After(time.Minute):
		t.Fatal("acme's worker did not ask for its Commands within a minute")
	}
	tellStop(t, addr)
	select {
	case what := <-first:
		if what != "it was told" {
			t.Errorf("the worker's end began as %s, want it told before", what)
		}
	case <-time.After(time.Minute):
		t.Fatal("the worker was not told to end within a minute of the stop")
	}
	select {
	case s := <-kept:
		if s.Reason != spec.EngineStopCommand {
			t.Errorf("the stop is kept as %q, want %q", s.Reason, spec.EngineStopCommand)
		}
	case <-time.After(time.Minute):
		t.Fatal("the engine did not end within a minute of the stop")
	}
}

// While a stop waits for a worker, the Engine's record names its fleet and
// how long it has, which is all a command can read with the socket closed;
// once the run has ended the record names none.
//
// What it costs when this fails: skein engine stop gives up 10 s into a
// worker's 30, and says the Engine did not stop.
func TestAStopLeavesWhichWorkerItWaitsFor(t *testing.T) {
	t.Parallel()
	runs, waits := make(chan struct{}), make(chan struct{})
	var once sync.Once
	kept := make(chan spec.EngineStop, 1)
	addr, _ := engine(t, Config{
		Stopped: func(s spec.EngineStop) error {
			switch {
			case s.Reason != "":
				kept <- s
			case slices.Equal(s.Ending, []string{"acme"}) && s.Within >= 10*time.Second:
				once.Do(func() { close(waits) })
			}
			return nil
		},
		Workers: spec.Workers{
			Inside: func(ctx context.Context, _ spec.Fleet) error {
				close(runs)
				<-ctx.Done()
				<-waits // it ends only once the record says it is waited for
				return nil
			},
			Env:   func(spec.Fleet) []string { return nil },
			Every: time.Hour, Again: time.Hour, Grace: 10 * time.Second,
		},
	})
	owns(t, addr, "acme", roster(t, "skein.toml"))
	select {
	case <-runs:
	case <-time.After(time.Minute):
		t.Fatal("acme's worker did not run within a minute")
	}
	tellStop(t, addr)
	select {
	case <-waits:
	case <-time.After(5 * time.Second):
		t.Fatal("no record named acme's worker as waited for")
	}
	select {
	case s := <-kept:
		if len(s.Ending) != 0 || s.Within != 0 {
			t.Errorf("the ended run's record still waits for %v", s.Ending)
		}
	case <-time.After(time.Minute):
		t.Fatal("the engine did not end within a minute of its worker")
	}
}
