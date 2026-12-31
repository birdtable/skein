//go:build cgo

package acceptance

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// restGrace is the least grace machine.toml takes, and pastGrace a time by
// which an Engine nothing needs has stopped: the grace and the asks around it.
// keptFor is how long one that is needed is watched: an Engine that took it
// for unneeded would have stopped a grace and one ask in.
const (
	restGrace = 10 * time.Second
	pastGrace = 3 * restGrace
	keptFor   = 2 * restGrace
)

// resting is a skein-engine that owns tidy, with the least grace.
type resting struct {
	p      *clitest.Process
	client engineclient.Client
	state  string // skein's state folder
	ended  chan clitest.Result
}

// restingEngine starts the built skein-engine over tidy's database as seed
// left it, with more in its environment, and hands it tidy, whose roster
// names no agent. Where more plants no fault, it waits for the first round of
// tidy's loop, which finds nothing to do.
func restingEngine(t *testing.T, more map[string]string, seed func(ctx context.Context, db *store.Writer) error) resting {
	t.Helper()
	_, env, _ := unkeptFleetMachine(t) // the stand-ins a round reads
	home := testkit.ShortDir(t)
	maps.Copy(env, map[string]string{clitest.VarHome: home, clitest.VarState: filepath.Join(home, "s"), clitest.VarConfig: filepath.Join(home, "c"), clitest.VarData: filepath.Join(home, "d")})
	maps.Copy(env, more)
	roster := filepath.Join(isolate.TempDir(t), "skein.toml")
	conf := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	if err := os.MkdirAll(filepath.Dir(conf), 0o700); err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string][]byte{
		roster: fmt.Appendf(nil, "fleet = \"tidy\"\nskein = \"0.1\"\nhome = '%s'\nlauncher = \"tmux\"\ncap = 1\n\n[agents]\n", filepath.Join(home, "fleet")),
		conf:   enginetest.Machine("[engine]\nrest_after = \"" + restGrace.String() + "\"\n"),
	} {
		if err := os.WriteFile(file, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if seed != nil {
		d, err := dirs.ReadHere(func(k string) string { return env[k] })
		if err != nil {
			t.Fatal(err)
		}
		db, err := store.OpenFleetWriter(t.Context(), d, "tidy")
		if err != nil {
			t.Fatal(err)
		}
		if err := seed(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	engine := installedEngine(t, func(folder string) { fake.Program(t, folder, "skein", fake.Sleep(10*time.Minute)) })
	r := resting{ended: make(chan clitest.Result, 1), state: filepath.Join(env[clitest.VarState], "skein")}
	r.p, r.client = engineUp(ctx, t, engine, isolate.TempDir(t), env)
	if _, err := r.client.Own(ctx, spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatalf("own tidy: %v\n%s", err, r.p.Out())
	}
	if more[loopFaultEnv] == "" {
		if err := loopRound(ctx, r.client, "tidy", time.Time{}); err != nil {
			t.Fatalf("%v\n%s", err, r.p.Out())
		}
	}
	go func() { r.ended <- r.p.Wait() }()
	return r
}

// stops holds the Engine to end by itself, with 0, saying why.
func (r resting) stops(t *testing.T) {
	t.Helper()
	select {
	case got := <-r.ended:
		if got.Code != 0 {
			t.Errorf("the Engine that stopped by itself: code %d:\n%s", got.Code, got.Stdout)
		}
	case <-time.After(pastGrace):
		t.Fatalf("the Engine still runs %s after the last thing that needed it:\n%s", pastGrace, r.p.Out())
	}
}

// staysFor holds the Engine to be up past its grace, for want.
func (r resting) staysFor(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-r.ended:
		t.Fatalf("the Engine stopped, code %d, want it kept up (%s):\n%s", got.Code, want, got.Stdout)
	case <-time.After(keptFor):
	}
	run, err := r.client.OwnRun(t.Context())
	if err != nil || !strings.Contains(run.NeededBy, want) || want == "" && run.NeededBy != "" || run.RestsAt != nil {
		t.Errorf("why it stays up: %q, stops at %v (%v), want %q and no time", run.NeededBy, run.RestsAt, err, want)
	}
}

// The built skein-engine stops by itself, with 0, once its grace has passed
// with nothing that needs it, and says so in the file a client reads with it
// down; an agent parked with nothing to come does not keep it up.
//
// What it costs when this fails: the Engine runs for good on a machine that
// has no use for it, or a person can't tell its rest from a fall.
func TestAnEngineNothingNeedsStopsByItself(t *testing.T) {
	t.Parallel()
	r := restingEngine(t, nil, func(ctx context.Context, db *store.Writer) error {
		return db.PutAgentState(ctx, agentRow(spec.AgentParked))
	})
	r.stops(t)
	if s, ran, err := engineclient.TracesAt(r.state).LastStop(); !ran || err != nil || s.Reason != spec.EngineStopRested || s.After != restGrace.String() {
		t.Errorf("its last stop: %+v %v %v, want rested after %s", s, ran, err, restGrace)
	}
}

// Each thing that needs the Engine keeps it up past its grace, and is named
// as why: an agent that runs, a start held for an account's reset, and a
// timer that brings an agent back. Their rounds end before they begin, so
// none changes a seeded row. A login unit's start keeps it up too, with
// nothing named: that Engine never stops by itself, and its round finds
// nothing to do.
//
// What it costs when this fails: the Engine stops under an agent, whose
// every tool call is then refused, or a start or a restart never comes.
func TestWhatNeedsTheEngineKeepsItUp(t *testing.T) {
	t.Parallel()
	machine := event.LocalMachine()
	for _, c := range []struct {
		name, want string
		env        map[string]string
		seed       func(ctx context.Context, db *store.Writer) error
	}{
		{name: "an agent that runs", want: "tidy's builder runs", seed: func(ctx context.Context, db *store.Writer) error {
			return db.PutAgentState(ctx, agentRow(spec.AgentRunning))
		}},
		{name: "a start held for an account", want: "tidy's builder waits to start", seed: func(ctx context.Context, db *store.Writer) error {
			return db.PutQueued(ctx, spec.Queued{Project: "tidy", Seq: 1, Action: spec.QueueStart, Agent: "builder", Machine: machine, State: spec.QueueHeld, NotBefore: time.Now().Add(time.Hour), CreatedAt: time.Now()})
		}},
		{name: "a restart timer", want: "tidy's builder has a crash_pause timer", seed: func(ctx context.Context, db *store.Writer) error {
			return db.PutHostTimer(ctx, spec.HostTimer{Project: "tidy", Machine: machine, Agent: "builder", Kind: spec.TimerCrashPause, FiresAt: time.Now().Add(time.Hour), SetAt: time.Now()})
		}},
		{name: "start at login", env: map[string]string{spec.EngineServiceEnv: "1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			env := maps.Clone(c.env)
			if c.seed != nil {
				env = map[string]string{loopFaultEnv: "tidy=panic"}
			}
			restingEngine(t, env, c.seed).staysFor(t, c.want)
		})
	}
}

// A call held open at the door keeps the Engine up for as long as it is
// open, and the Engine stops a grace after it ends.
//
// What it costs when this fails: a person's command loses its answer half
// way, or one that ended keeps the Engine up for good.
func TestAHeldOpenCommandKeepsTheEngineUp(t *testing.T) {
	t.Parallel()
	r := restingEngine(t, nil, nil)
	ctx, release := context.WithCancel(t.Context())
	defer release()
	let := make(chan struct{})
	go func() {
		defer close(let)
		for ctx.Err() == nil {
			if _, _, err := r.client.Pending(ctx, "tidy", true, spec.EngineWaitMost); err != nil {
				return
			}
		}
	}()
	r.staysFor(t, "is connected")
	release()
	<-let
	r.stops(t)
}

// agentRow is builder's row on this machine in state.
func agentRow(state string) spec.AgentState {
	now := time.Now()
	return spec.AgentState{Project: "tidy", Agent: "builder", Machine: event.LocalMachine(), State: state, Launcher: "tmux", Since: now, Seen: now}
}
