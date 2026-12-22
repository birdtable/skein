//go:build cgo

package acceptance

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

const (
	// loopsEnv has skein-engine run each fleet's loop inside itself.
	loopsEnv = "SKEIN_ENGINE_LOOPS"
	// loopFaultEnv plants a fault in one fleet's loop: "<fleet>=panic", in a
	// goroutine a round starts, or "<fleet>=hang", in a step that does not
	// end when it is told to.
	loopFaultEnv = "SKEIN_ENGINE_LOOP_FAULT"
)

// loopFleets is a running skein-engine that keeps two fleets, acme and tidy,
// each a roster init wrote, with the loops inside. The skein beside it is a
// stand-in that writes a line for each worker it is started as.
type loopFleets struct {
	engine  *clitest.Process
	client  engineclient.Client
	state   string
	started string // a line for each worker process started
}

func loopsInside(ctx context.Context, t *testing.T, more map[string]string) loopFleets {
	t.Helper()
	dir, env, _ := unkeptFleetMachine(t)        //nolint:contextcheck // clitest runs the built binary under its own timeout, with no context to take
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine's socket is in the state folder, held to a socket path's length
	env[loopsEnv] = "inside"
	maps.Copy(env, more)
	conf := filepath.Join(env["XDG_CONFIG_HOME"], "skein")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	// the least a round's limit takes, so a planted hang is given up within the case
	if err := os.WriteFile(filepath.Join(conf, "machine.toml"), []byte("[engine]\nround_limit = \"1m\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rosters := map[string]string{}
	for _, name := range []string{"acme", "tidy"} {
		in := filepath.Join(dir, name)
		if err := os.Mkdir(in, 0o700); err != nil {
			t.Fatal(err)
		}
		if r := clitest.RunIn(t, in, env, "init", "--project", name, "--repo", "me/"+name, "--apply"); r.Code != 0 { //nolint:contextcheck // clitest runs the built binary under its own timeout, with no context to take
			t.Fatalf("init %s: exit %d:\n%s", name, r.Code, r.Out())
		}
		rosters[name] = filepath.Join(in, "skein.toml")
	}
	l := loopFleets{state: filepath.Join(env["XDG_STATE_HOME"], "skein"), started: filepath.Join(isolate.TempDir(t), "started")}
	program := installedEngine(t, func(folder string) {
		fake.Program(t, folder, "skein",
			fake.When("*engine worker*", fake.AppendFile(l.started, "worker\n"), fake.Sleep(10*time.Minute)),
			fake.Sleep(10*time.Minute)) // Skein Web
	})
	l.engine, l.client = engineUp(ctx, t, program, dir, env)
	for name, file := range rosters {
		if r := clitest.RunIn(t, filepath.Dir(file), env, "setup", "--apply"); r.Code != 0 { //nolint:contextcheck // clitest runs the built binary under its own timeout, with no context to take
			t.Fatalf("setup %s: exit %d:\n%s", name, r.Code, r.Out())
		}
		if _, err := l.client.Own(ctx, spec.Fleet{Name: name, File: file}); err != nil {
			t.Fatalf("own %s: %v\n%s", name, err, l.engine.Out())
		}
	}
	return l
}

// round waits for a round of fleet that finished after since, a time to the
// second, and is when it did.
func (l loopFleets) round(ctx context.Context, t *testing.T, fleet string, since time.Time) time.Time {
	t.Helper()
	for {
		at, err := worker.LastRound(l.state, fleet)
		if err == nil && at.After(since) {
			return at
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no round of %s finished after %s (last %s, %v); %d worker processes were started; the Engine said:\n%s", fleet, since.Format(time.TimeOnly), at.Format(time.TimeOnly), err, l.workers(), l.engine.Out())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (l loopFleets) workers() int {
	b, _ := os.ReadFile(l.started)
	return strings.Count(string(b), "\n")
}

// ends is how often fleet's loop ended by a fault, as the Engine keeps it.
func (l loopFleets) ends(ctx context.Context, t *testing.T, fleet string) int {
	t.Helper()
	all, err := l.client.Keeping(ctx)
	if err != nil {
		t.Fatalf("what the Engine keeps: %v\n%s", err, l.engine.Out())
	}
	for _, k := range all {
		if k.Fleet == fleet {
			return k.Ends
		}
	}
	return 0
}

// The Engine runs the rounds of each fleet it keeps, and starts no worker
// process for any: the skein beside it is a stand-in that would say so.
//
// What it costs when this fails: a machine at rest holds a process, with
// its own heap and wake-ups, for every fleet on it.
func TestTheEngineRunsEachKeptFleetWithNoWorkerProcess(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	l := loopsInside(ctx, t, nil)
	for _, fleet := range []string{"acme", "tidy"} {
		l.round(ctx, t, fleet, time.Time{})
	}
	if n := l.workers(); n != 0 {
		t.Errorf("%d worker processes were started for two kept fleets, want none", n)
	}
	if r := l.engine.Stop(); r.Code != 0 {
		t.Errorf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
	}
}

// A fault planted in one fleet's loop, a panic in a goroutine its round
// starts or a step that never ends, leaves the Engine answering and the
// other fleet's rounds running, and is counted against the one fleet.
//
// What it costs when this fails: one project's fault refuses every tool
// call of every project on the machine, or holds their rounds.
func TestAFaultInOneFleetsLoopLeavesTheEngineAndTheOtherRunning(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"panic", "hang"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
			defer cancel()
			l := loopsInside(ctx, t, map[string]string{loopFaultEnv: "acme=" + fault})
			for l.ends(ctx, t, "acme") == 0 {
				select {
				case <-ctx.Done():
					t.Fatalf("acme's planted %s was not counted; %d worker processes were started; the Engine said:\n%s", fault, l.workers(), l.engine.Out())
				case <-time.After(200 * time.Millisecond):
				}
			}
			now := time.Now()
			if err := l.client.Up(ctx); err != nil {
				t.Fatalf("the Engine, after acme's %s: %v\n%s", fault, err, l.engine.Out())
			}
			l.round(ctx, t, "tidy", now)
			if n := l.ends(ctx, t, "tidy"); n != 0 {
				t.Errorf("tidy's loop ended %d times by acme's %s", n, fault)
			}
			if r := l.engine.Stop(); r.Code != 0 {
				t.Errorf("the Engine's stop after acme's %s: code %d:\n%s", fault, r.Code, r.Stdout)
			}
		})
	}
}
