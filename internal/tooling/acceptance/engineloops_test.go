//go:build cgo

package acceptance

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// loopFaultEnv plants a fault in one fleet's loop: "<fleet>=panic", in a
// goroutine a round starts, or "<fleet>=hang:<time>", in a step that does
// not end when it is told to, given up after time: that fleet's round
// limit and the Engine's grace for a loop, 15m and 30s where none is planted.
const loopFaultEnv = "SKEIN_ENGINE_LOOP_FAULT"

// loopFleets is a running skein-engine that a person handed two fleets, acme
// and tidy, each a roster init wrote. The skein beside it is a stand-in that
// writes a line each time it is started as an engine command but Skein Web.
type loopFleets struct {
	env     map[string]string
	client  engineclient.Client
	started string // that line, one a start
}

func loopsInside(t *testing.T, more map[string]string) loopFleets {
	t.Helper()
	_, env, _ := unkeptFleetMachine(t)
	env["XDG_STATE_HOME"], env["XDG_RUNTIME_DIR"] = testkit.ShortDir(t), testkit.ShortDir(t) // the Engine's socket, held to a socket path's length
	maps.Copy(env, more)
	engineBesideSkein(t, env) // which up looks for before it hands a fleet over
	conf := filepath.Join(env["XDG_CONFIG_HOME"], "skein")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	// the least it takes: a kept fleet's next round comes within the case
	if err := os.WriteFile(filepath.Join(conf, "machine.toml"), enginetest.Machine("[engine]\nsafety_round = \"10s\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := loopFleets{env: env, client: engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein")), started: filepath.Join(isolate.TempDir(t), "started")}
	program := installedEngine(t, func(folder string) {
		fake.Program(t, folder, "skein",
			fake.When("*engine web*", fake.Sleep(10*time.Minute)), // Skein Web, which is no fleet's
			fake.When("*engine *", fake.AppendFile(l.started, "worker\n")),
			fake.Sleep(10*time.Minute))
	})
	from := isolate.TempDir(t)
	service := func() func() { return enginetest.AsServiceOf(t, program, from, env) }
	service() // a command's, until a login service's takes its place
	for _, name := range []string{"acme", "tidy"} {
		dir := isolate.TempDir(t)
		in := func(args ...string) clitest.Result { t.Helper(); return clitest.RunIn(t, dir, env, args...) }
		for _, args := range [][]string{{"fleet", "init", "--name", name, "--repo", "me/" + name, "--apply"}, {"fleet", "init", "--apply"}} {
			if r := in(args...); r.Code != 0 {
				t.Fatalf("%s: %v: exit %d:\n%s", name, args, r.Code, r.Out())
			}
		}
		handedOver(t, name, env, in, service)
	}
	return l
}

// round waits for a round of fleet's loop that ended after since, as the
// Engine lists it.
func (l loopFleets) round(ctx context.Context, t *testing.T, fleet string, since time.Time) {
	t.Helper()
	if err := loopRound(ctx, l.client, fleet, since); err != nil {
		t.Fatalf("%v; %d worker processes were started; the Engine said:\n%s", err, l.workers(), enginetest.Output(l.env))
	}
}

// loopRound waits, within ctx, for a round of fleet's loop that ended after
// since, as client's Engine lists it.
func loopRound(ctx context.Context, client engineclient.Client, fleet string, since time.Time) error {
	for {
		own, err := client.OwnRun(ctx)
		if err == nil && slices.ContainsFunc(own.Processes, func(p spec.EngineProcess) bool {
			return p.Role == spec.ProcessLoop && p.Fleet == fleet && slices.ContainsFunc(p.Rounds, func(r spec.EngineRound) bool { return r.At.After(since) })
		}) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("no round of %s ended after %s: %w", fleet, since.Format(time.TimeOnly), cmp.Or(err, ctx.Err()))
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
		t.Fatalf("what the Engine keeps: %v\n%s", err, enginetest.Output(l.env))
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
	l := loopsInside(t, nil)
	for _, fleet := range []string{"acme", "tidy"} {
		l.round(ctx, t, fleet, time.Time{})
	}
	if n := l.workers(); n != 0 {
		t.Errorf("%d worker processes were started for two kept fleets, want none", n)
	}
	enginetest.Stop(t, l.env)
}

// A fault planted in one fleet's loop, a panic in a goroutine its round
// starts or a step that never ends, leaves the Engine answering and the
// other fleet's rounds running, and is counted against the one fleet.
//
// What it costs when this fails: one project's fault refuses every tool
// call of every project on the machine, or holds their rounds.
func TestAFaultInOneFleetsLoopLeavesTheEngineAndTheOtherRunning(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"panic", "hang:5s"} {
		name, _, _ := strings.Cut(fault, ":")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
			defer cancel()
			l := loopsInside(t, map[string]string{loopFaultEnv: "acme=" + fault})
			for l.ends(ctx, t, "acme") == 0 {
				select {
				case <-ctx.Done():
					t.Fatalf("acme's planted %s was not counted; %d worker processes were started; the Engine said:\n%s", fault, l.workers(), enginetest.Output(l.env))
				case <-time.After(200 * time.Millisecond):
				}
			}
			now := time.Now()
			if err := l.client.Up(ctx); err != nil {
				t.Fatalf("the Engine, after acme's %s: %v\n%s", fault, err, enginetest.Output(l.env))
			}
			l.round(ctx, t, "tidy", now)
			if n := l.ends(ctx, t, "tidy"); n != 0 {
				t.Errorf("tidy's loop ended %d times by acme's %s", n, fault)
			}
			enginetest.Stop(t, l.env)
		})
	}
}
