package plan

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The watch: a trigger runs a round at once, an account's reset
// runs one at its time, the safety round runs one, and each round applies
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
			Triggers: []Trigger{func(ctx context.Context, ch chan<- Event) {
				for {
					select {
					case <-ctx.Done():
						return
					case why := <-trig:
						send(ctx, ch, Event{Why: why})
					}
				}
			}},
			Round: func(_ context.Context, wake Wake) (Plan, error) {
				why := wake.Why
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
		if !strings.HasPrefix(got, "the watch started; changed: runs.jsonl; the safety round;") ||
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
// fires while a start waits on memory, and neither fires for nothing; with
// no start waiting, memory is not read.
func TestTheTriggersFireOnAChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := t.TempDir() + "/runs.jsonl"
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch := make(chan Event, 4)
		go Changed(time.Second, path)(ctx, ch)
		var avail int64 = 1 << 30
		var mu sync.Mutex
		reads := 0
		go Freed(time.Second, func(string) machine.Info {
			mu.Lock()
			defer mu.Unlock()
			reads++
			a := avail
			return machine.Info{Available: &a}
		}, "", 2<<30, func() bool { return true })(ctx, ch)
		idle := 0
		go Freed(time.Second, func(string) machine.Info { idle++; return machine.Info{} }, "", 2<<30, func() bool { return false })(ctx, ch)
		pass(time.Second)
		select {
		case why := <-ch:
			t.Fatalf("fired for nothing: %+v", why)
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
				got[strings.SplitN(why.Why, ":", 2)[0]] = true
			default:
				t.Fatalf("only %v", got)
			}
		}
		if !got["changed"] || !got["memory freed"] {
			t.Errorf("%v", got)
		}
		if idle != 0 || reads == 0 {
			t.Errorf("memory read %d times with no start waiting on it, %d with one", idle, reads)
		}
	})
}

// A round's own watch line does not trigger the next round: up --apply
// --watch logs one to the ledger every round, and in the first live trial
// that write ran a round every two seconds for as long as the watch ran.
// Any other line still runs one, named by the ledger alone. It fails
// against the trigger that fired on any change of the file.
func TestTheWatchDoesNotWakeItselfWithItsOwnLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		appendLine := func(action string) {
			if err := ledger.Append(paths.Dirs{State: dir}, ledger.Line{Project: "acme", Action: action, Reason: "x"}); err != nil {
				t.Fatal(err)
			}
		}
		rounds := make(chan string, 16)
		w := &Watcher{Floor: time.Hour,
			Triggers: []Trigger{RunsChanged(time.Second, ledgerOf(dir))},
			Round: func(_ context.Context, wake Wake) (Plan, error) {
				why := wake.Why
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

// A line that lands after the ledger trigger is made and before its
// goroutine first reads the ledger is still a change: the baseline is the
// ledger as it stood when the trigger was made, so a stand-down that lands
// while a loaded machine is slow to start the poll runs its round, and not
// the floor's, a minute on. It fails against the trigger that took its
// baseline in its goroutine.
func TestALineBeforeTheTriggersFirstReadStillRunsARound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := isolate.TempDir(t)
		trigger := RunsChanged(time.Second, ledgerOf(dir))
		if err := ledger.Append(paths.Dirs{State: dir}, ledger.Line{Project: "acme", Action: ledger.Closed, Reason: "x"}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch := make(chan Event, 4)
		go trigger(ctx, ch)
		pass(time.Second)
		select {
		case <-ch:
		default:
			t.Fatal("a line landed before the trigger's first read ran no round")
		}
	})
}

// A ledger the first read could not read is read again on the first poll,
// and whatever landed meanwhile runs a round: after a failed first read
// anything may have landed.
func TestAFailedFirstReadFiresOnTheFirstPoll(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		reads := 0
		read := func(int) ([]spec.LedgerLine, int, int, error) {
			reads++
			if reads == 1 {
				return nil, 0, 0, errors.New("not yet")
			}
			return nil, 0, 0, nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch := make(chan Event, 4)
		go RunsChanged(time.Second, read)(ctx, ch)
		pass(time.Second)
		select {
		case <-ch:
		default:
			t.Fatal("a first read that failed ran no round on the first poll")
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
			[]Trigger{func(ctx context.Context, ch chan<- Event) { <-trig; send(ctx, ch, Event{Why: "freed"}) }},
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

// ledgerOf is acme's ledger under state, in the Book of these tests.
func ledgerOf(state string) Ledger {
	return LedgerOf(paths.Dirs{State: state}, "acme")
}

// The watchdog is told each round as it starts and let go only once the
// round and its telling are done, so a hang in either is bounded.
//
// What it costs when this fails: a round hung in its telling runs past
// [engine] round_limit unseen, and the fleet's worker never ends to be
// run again.
func TestTheWatchdogHoldsEachRoundAndItsTelling(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var seen []string
		say := func(s string) { mu.Lock(); seen = append(seen, s); mu.Unlock() }
		w := &Watcher{Floor: time.Minute,
			Watchdog: func(string) func() { say("armed"); return func() { say("done") } },
			Round:    func(context.Context, Wake) (Plan, error) { say("round"); return Plan{}, nil },
			Rounds:   func(string, Plan, error) { say("told") }}
		ctx, cancel := context.WithCancel(context.Background())
		ended := make(chan error)
		go func() { ended <- w.Run(ctx) }()
		synctest.Wait()
		pass(time.Minute)
		cancel()
		if err := <-ended; err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		want := []string{"armed", "round", "told", "done", "armed", "round", "told", "done"}
		if strings.Join(seen, "|") != strings.Join(want, "|") {
			t.Errorf("seen %q, want %q", seen, want)
		}
	})
}
