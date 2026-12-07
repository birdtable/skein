package plan

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// The watch: a trigger runs a round at once, an account's reset
// runs one at its time, the floor timer runs one, and each round applies
// what it planned. In a synctest bubble, so nothing waits a real minute.
//
// What it costs when this fails: a stand-down frees a seat and the queue
// sits until morning.
func TestTheWatchRunsARoundOnEachTrigger(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		trig := make(chan string)
		// half a minute off the floor's beat, so the reset and a floor
		// round never fall due at one instant
		reset := time.Now().Add(40*time.Minute + 30*time.Second)
		var mu sync.Mutex
		var whys []string
		w := &Watcher{Floor: time.Minute,
			Triggers: []Trigger{func(ctx context.Context, ch chan<- string) {
				for {
					select {
					case <-ctx.Done():
						return
					case why := <-trig:
						send(ctx, ch, why)
					}
				}
			}},
			Round: func(_ context.Context, why string) (Plan, error) {
				mu.Lock()
				whys = append(whys, why)
				mu.Unlock()
				return Plan{Actions: []Action{{Do: Queued, Agent: "b", Until: &reset}}}, nil
			}}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error)
		go func() { done <- w.Run(ctx) }()
		synctest.Wait()
		trig <- "changed: runs.jsonl"
		synctest.Wait()
		pass(time.Minute)
		pass(40 * time.Minute)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		got := strings.Join(whys, "; ")
		if !strings.HasPrefix(got, "the watch started; changed: runs.jsonl; the floor timer;") ||
			!strings.HasSuffix(got, "; a held start's limit reset") {
			t.Errorf("%s", got)
		}
	})
	// a plan with nothing waiting on a time sets no timer of its own
	if (Plan{Actions: []Action{{Do: Leave}}}).Next() != nil {
		t.Error("a plan with no Until has a next time")
	}
}

// The triggers: a changed file fires, memory climbing back over the floor
// fires, and neither fires for nothing.
func TestTheTriggersFireOnAChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := t.TempDir() + "/runs.jsonl"
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch := make(chan string, 4)
		go Changed(time.Second, path)(ctx, ch)
		var avail int64 = 1 << 30
		var mu sync.Mutex
		go Freed(time.Second, func(string) machine.Info {
			mu.Lock()
			defer mu.Unlock()
			a := avail
			return machine.Info{Available: &a}
		}, "", 2<<30)(ctx, ch)
		pass(time.Second)
		select {
		case why := <-ch:
			t.Fatalf("fired for nothing: %s", why)
		default:
		}
		if err := writeFile(path, "x"); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		avail = 3 << 30
		mu.Unlock()
		pass(time.Second)
		got := map[string]bool{}
		for range 2 {
			select {
			case why := <-ch:
				got[strings.SplitN(why, ":", 2)[0]] = true
			default:
				t.Fatalf("only %v", got)
			}
		}
		if !got["changed"] || !got["memory freed"] {
			t.Errorf("%v", got)
		}
	})
}

// A round's own watch line does not trigger the next round: up --apply
// --watch logs one to runs.jsonl every round, and in the first live trial
// that write ran a round every two seconds for as long as the watch ran.
// Any other line still runs one, named by the file alone. It fails
// against the trigger that fired on any change of the file.
func TestTheWatchDoesNotWakeItselfWithItsOwnLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		path := dir + "/runs.jsonl"
		appendLine := func(action string) {
			b, _ := json.Marshal(ledger.Line{Schema: ledger.Schema, Project: "acme", Action: action, Reason: "x"})
			f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := f.Write(append(b, '\n')); err != nil {
				t.Fatal(err)
			}
		}
		rounds := make(chan string, 16)
		w := &Watcher{Floor: time.Hour,
			Triggers: []Trigger{RunsChanged(time.Second, fileOf(dir))},
			Round: func(_ context.Context, why string) (Plan, error) {
				appendLine(ledger.Watch)
				rounds <- why
				return Plan{}, nil
			}}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error)
		go func() { done <- w.Run(ctx) }()
		<-rounds
		for i := range 5 {
			pass(time.Second)
			select {
			case why := <-rounds:
				t.Fatalf("poll %d ran a round for the watch's own line: %s", i, why)
			default:
			}
		}
		appendLine(ledger.Closed)
		pass(time.Second)
		select {
		case why := <-rounds:
			if why != "changed: the ledger" {
				t.Errorf("the stand-down's round says %q, want the ledger named", why)
			}
		default:
			t.Fatal("a stand-down's line ran no round")
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

// With run --wait, a start held past its deadline expires with its last
// reason; one a trigger admits starts before the deadline. In a synctest
// bubble, the floor's timer moves the bubble's time, not the wall's.
func TestAWaitExpiresOrIsAdmitted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now // the bubble's clock
		tries := 0
		start := now()
		reason, expired, err := WaitFor(context.Background(), now, start.Add(30*time.Minute), time.Minute, nil,
			func(context.Context) (bool, string, error) { tries++; return false, "cap 12 reached", nil })
		if err != nil || !expired || reason != "cap 12 reached" || tries != 31 {
			t.Errorf("%q %v %v %d tries", reason, expired, err, tries)
		}
		if waited := now().Sub(start); waited != 30*time.Minute {
			t.Errorf("the wait took %s of the bubble's time, not its 30m deadline", waited)
		}
		trig := make(chan struct{})
		n := 0
		start = now()
		reason, expired, err = WaitFor(context.Background(), now, start.Add(time.Hour), time.Hour,
			[]Trigger{func(ctx context.Context, ch chan<- string) { <-trig; send(ctx, ch, "freed") }},
			func(context.Context) (bool, string, error) {
				n++
				if n == 1 {
					close(trig)
					return false, "memory", nil
				}
				return true, "started", nil
			})
		if waited := now().Sub(start); err != nil || expired || reason != "started" || waited != 0 {
			t.Errorf("a trigger's admit: %q %v %v, after %s", reason, expired, err, waited)
		}
	})
}

func writeFile(p, s string) error { return os.WriteFile(p, []byte(s), 0o600) }

// pass lets d go by on a synctest bubble's clock, which moves only once
// every goroutine in the bubble waits, then waits for what d set going to
// settle. Called only inside synctest.Test.
func pass(d time.Duration) {
	<-time.After(d)
	synctest.Wait()
}

// fileOf is acme's ledger in the file under state, the Book of these tests.
func fileOf(state string) Ledger {
	return func() ([]ledger.Line, int, error) { return ledger.File{}.Lines(paths.Dirs{State: state}, "acme") }
}
