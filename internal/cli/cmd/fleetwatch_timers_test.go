package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// soonRows is one working agent's last event, dated on its first read so
// that it comes to age two seconds later, however slow the round is.
type soonRows struct {
	agent, session string
	age            time.Duration

	once *sync.Once
	at   *time.Time
}

func (r soonRows) Between(string, time.Time, time.Time) (spec.SpoolRead, error) {
	r.once.Do(func() { *r.at = time.Now().Add(2*time.Second - r.age) })
	return spec.SpoolRead{Events: []spec.SpoolEvent{{ID: "q.tool.before.1", TS: *r.at, Project: "acme", Agent: r.agent, Session: r.session,
		Kind: spec.SpoolToolBefore, Src: "hook", Data: map[string]any{"tool": "Bash", "target": "make e2e"}}}}, nil
}

// aliveHere puts the test's own process in each session of p's list, one
// that is alive on every system: pid 1 is none on Windows.
func aliveHere(t *testing.T, p *project) {
	t.Helper()
	list := filepath.Join(p.claude, "fake-agents.json")
	b, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.ReplaceAll(b, []byte(`"pid":1,`), fmt.Appendf(nil, `"pid":%d,`, os.Getpid()))
	if err := os.WriteFile(list, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A clocked rule reads the one agent it is of: with ten agents running and
// nothing on the Engine's stream, a3's stall_after and its silence_read each
// start a round at their time, which asks the launcher about a3 alone.
//
// What it costs when this fails: with no periodic round a stalled agent is
// never told of, or each timer of each agent reads the whole fleet.
func TestATimerReadsItsOwnAgentAndNoOther(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	for why, age := range map[string]time.Duration{ //nolint:paralleltest // serial, as the test
		"a3 reaches stall_after with no event":                   15 * time.Minute,
		"a3 works, and nothing was heard of it for silence_read": 2 * time.Minute,
	} {
		t.Run(why, func(t *testing.T) {
			swap(t, &watchGap, 10*time.Millisecond)
			p := newProject(t, tenAgents())
			state := map[string]string{}
			for i := range 10 {
				name := fmt.Sprintf("a%d", i)
				p.worktree(t, name)
				p.fake.Hold("acme", name)
				state[name] = "idle"
			}
			state["a3"] = "busy"
			p.session(t, state)
			aliveHere(t, p)
			dryRun(t, false)
			swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
			swap(t, &EngineStream, func(string) spec.EngineStream { return plantedStream{moves: make(chan spec.Moved)} })
			rows := soonRows{agent: "a3", session: "11111111-1111-4111-8111-111111111113", age: age, once: &sync.Once{}, at: &time.Time{}}
			t.Cleanup(spec.RegisterEvents(func(string) spec.EventSource { return rows }))
			d := envDirs(t)
			for _, dir := range []string{d.State, d.Cache} {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := ensurePlugin(d); err != nil {
				t.Fatal(err)
			}
			aged(t, filepath.Dir(p.file), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("LOCALAPPDATA"))
			fl, code := openFleet(d, p.file)
			if fl == nil {
				t.Fatal(code)
			}
			cost := &engine.Rounds{Now: time.Now, CPU: func() (time.Duration, error) { return time.Second, nil }}
			ended := func(n int) bool {
				for end := time.Now().Add(20 * time.Second); time.Now().Before(end); <-time.After(5 * time.Millisecond) {
					if len(cost.Last()) >= n {
						return true
					}
				}
				return false
			}
			var one []string
			capture(t, func() int {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				done := make(chan int)
				go func() { done <- watchMeasured(ctx, fl, cost) }()
				if !ended(1) {
					t.Error("the first round did not end")
					return 0
				}
				whole := len(p.fake.Calls)
				if !ended(2) {
					t.Error("its time came, and no round ran")
					return 0
				}
				one = slices.Clone(p.fake.Calls[whole:])
				cancel()
				return <-done
			})
			if t.Failed() {
				return
			}
			if got := cost.Last()[1].Why; got != why {
				t.Fatalf("the round after ran for %q", got)
			}
			if want := []string{"state a3"}; !slices.Equal(one, want) {
				t.Errorf("the launcher was asked %v, want %v", one, want)
			}
		})
	}
}

// Each event that says an agent works puts its stall off by the whole
// stall_after, though no round read it, and one that says nothing of work
// leaves it. An agent with no stall set, as one that began its turn since
// the last round, has one from then on.
//
// What it costs when this fails: an agent in a long turn is read every
// stall_after though it is heard all the time, or one that hangs in its
// first step is never told of.
func TestAWorkingAgentsEventPutsOffItsStall(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		c := &workerClocks{timers: loop.NewTimers(), after: &atomic.Int64{}, stall: &atomic.Int64{}}
		c.silence = loop.Silence{Timers: c.timers, After: func() time.Duration { return 0 }}
		c.stall.Store(int64(15 * time.Minute))
		c.timers.Set(fromWatch, nil, []spec.Clocked{{Agent: "a3", Rule: spec.ClockSilence, At: start.Add(15 * time.Minute)}})
		due := func(when string, want time.Duration) {
			t.Helper()
			if got := c.timers.Next().Sub(start); got != want {
				t.Errorf("%s: the first stall is due at %s, want %s", when, got, want)
			}
		}
		<-time.After(10 * time.Minute)
		c.heard(spec.Moved{Agent: "a3", What: spec.SpoolSample})
		due("a sample", 15*time.Minute)
		c.heard(spec.Moved{Agent: "a3", What: spec.SpoolToolBefore})
		due("a tool call", 25*time.Minute)
		c.timers.Set(fromWatch, nil, nil)
		c.heard(spec.Moved{Agent: "a4", What: spec.SpoolTurnStart})
		due("a turn begun since the last round", 25*time.Minute)
	})
}

// A round that fails, or that leaves the session list unread, is made again
// for what woke it, with nothing else happening: its timer was spent on a
// read that did not come.
//
// What it costs when this fails: one unread list at the moment an agent's
// timer comes due, and its stall is never told of.
func TestARoundThatReadNothingIsMadeAgain(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	for name, spoil := range map[string]func(t *testing.T, p *project) (mend func()){ //nolint:paralleltest // serial, as the test
		"the launcher's list": func(_ *testing.T, p *project) func() {
			p.fake.Fail["listall"], p.fake.Fail["list"] = errors.New("no answer"), errors.New("no answer")
			return func() {}
		},
		"claude's session list": func(t *testing.T, p *project) func() {
			t.Helper()
			mode := filepath.Join(p.claude, "fake-mode")
			if err := os.WriteFile(mode, []byte("fail"), 0o600); err != nil {
				t.Fatal(err)
			}
			return func() { _ = os.Remove(mode) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			swap(t, &watchGap, 10*time.Millisecond)
			swap(t, &watchRetry, 100*time.Millisecond)
			p := newProject(t, tenAgents())
			for i := range 10 {
				p.fake.Hold("acme", fmt.Sprintf("a%d", i))
			}
			p.session(t, map[string]string{"a3": "busy"})
			aliveHere(t, p)
			dryRun(t, false)
			swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
			stream := plantedStream{moves: make(chan spec.Moved)}
			swap(t, &EngineStream, func(string) spec.EngineStream { return stream })
			if err := ensurePlugin(envDirs(t)); err != nil {
				t.Fatal(err)
			}
			aged(t, filepath.Dir(p.file), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("LOCALAPPDATA"))
			fl, code := openFleet(envDirs(t), p.file)
			if fl == nil {
				t.Fatal(code)
			}
			cost := &engine.Rounds{Now: time.Now, CPU: func() (time.Duration, error) { return time.Second, nil }}
			again := func() (n int) {
				for _, r := range cost.Last() {
					if r.Why == "the Engine: read the whole fleet again" {
						n++
					}
				}
				return n
			}
			until := func(ok func() bool) bool {
				for end := time.Now().Add(15 * time.Second); time.Now().Before(end); <-time.After(5 * time.Millisecond) {
					if ok() {
						return true
					}
				}
				return false
			}
			capture(t, func() int {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				done := make(chan int)
				go func() { done <- watchMeasured(ctx, fl, cost) }()
				until(func() bool { return len(cost.Last()) > 0 })
				// until the rounds the first one's own files woke are over: one
				// that ran after the fault is planted would take it
				for n := 0; n < len(cost.Last()); <-time.After(time.Second) {
					n = len(cost.Last())
				}
				mend := spoil(t, p)
				stream.moves <- spec.Moved{Project: "acme"}
				if !until(func() bool { return again() == 1 }) {
					t.Error("the round to spoil did not run")
				}
				mend()
				if !until(func() bool { return again() > 1 }) {
					var ran []string
					for _, r := range cost.Last() {
						ran = append(ran, r.Why+" failed: "+r.Failed)
					}
					t.Errorf("the round that read nothing was not made again; the rounds were %q", ran)
				}
				cancel()
				return <-done
			})
		})
	}
}

// Rounds that read nothing one after another are made again after a minute,
// two, four and so on, 10 at the most, one for the whole fleet whatever woke
// each; one that reads starts again from a minute.
//
// What it costs when this fails: a config home whose list never answers has
// the fleet read whole each minute, or once an agent, for ever.
func TestARoundThatKeepsReadingNothingIsMadeAgainLater(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		c := &workerClocks{timers: loop.NewTimers()}
		wakes := []plan.Wake{{Why: "the safety round"}, {Why: "a3 stalls", Agents: []string{"a3"}}, {Why: "a4 stalls", Agents: []string{"a4"}}}
		waits := func() (got []time.Duration) {
			for i := range 6 {
				c.again(wakes[i%len(wakes)])
				got = append(got, time.Until(c.timers.Next()))
				<-time.After(time.Second)
			}
			return got
		}
		want := []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute}
		if got := waits(); !slices.Equal(got, want) {
			t.Errorf("made again after %v, want %v", got, want)
		}
		c.answered()
		if next := c.timers.Next(); !next.IsZero() {
			t.Errorf("a round that read leaves one to be made again in %s", time.Until(next))
		}
		if got := waits(); !slices.Equal(got, want) {
			t.Errorf("once a round read, made again after %v, want %v", got, want)
		}
	})
}
