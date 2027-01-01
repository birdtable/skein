//go:build cgo

package main

// The gate of gate_test.go with the real skein-engine asking: it starts the
// skein-database beside it, which here is this test binary under that name,
// ended at the steps a case orders.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/daylog"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	appengine "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/database/upkeep"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/refused"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// An order ends the ordered skein-database at a step of its start or of a
// write. A case's orders stand in a file of its state folder and are met in
// their order, each once; those met stand in another, a line each.
type order struct{ How, Step string }

const (
	ordersFile = "test-orders.json"
	metFile    = "test-orders-met"
	goOnFile   = "test-go-on"

	byKill = "killed"
	byHang = "hung"   // it stands still, its health too, until it is ended
	byWait = "waited" // the one write waits until the go-on file is there
	// its database's close never returned: nothing of it is stored from then on
	byUnclosed = "unclosed"

	callWait = 12 * time.Second // a tool call's budget (hookask.TimeoutTool)
	soon     = 50 * time.Millisecond
	// ends is how long a case may take: a hung skein-database is ended after
	// 30 s, and past three starts in a row the Engine makes one each 10 s.
	ends = 3 * time.Minute
)

// asDatabase is whether this process was started as the skein-database beside
// a skein-engine: by its file's name, since it is given no variable of a test.
func asDatabase() bool {
	exe, err := os.Executable()
	return err == nil && filepath.Base(exe) == gp.LocalFileName(spec.DatabaseProgram)
}

// ordered is skein-database as run starts it, with the case's orders met.
func ordered(ctx context.Context) int {
	defer dayLog(os.Getenv, daylog.Kept)()
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(os.Stderr, format+"\n", a...) } //nolint:forbidigo // its day log
	d, err := dirs.ReadHere(os.Getenv)
	if err != nil {
		say("%v", err)
		return 1
	}
	sockets, err := dirs.Sockets(d)
	if err != nil {
		say("%v", err)
		return 1
	}
	o := &orders{state: d.State, say: say}
	all := databases{dirs: d, say: say}
	keeper := &upkeep.Keeper{Disk: all.disk("box"), Host: "box", By: spec.DatabaseProgram, Say: say, Rule: upkeep.RuleIn, Schedule: upkeep.ScheduleIn}
	self, err := os.Executable()
	if err != nil {
		say("%v", err)
		return 1
	}
	err = process.Run(ctx, process.Config{State: d.State, Sockets: sockets, Start: ownStart(say), Build: "a build", Program: self,
		Databases: steppingOpener{databases: all, at: o.at, unclosed: &o.unclosed}, Machine: "box",
		Upkeep: keeper.Order, Keep: keeper.Keep, Footprints: keeper.Footprints,
		Installed: installedEngine(self),
		Waiting:   func() (int, error) { o.at(""); return 0, nil }, // every answer passes here
		Step:      o.at, Say: say})
	if err != nil {
		say("%v", err)
		return 1
	}
	return 0
}

// orders are the case's, as its skein-database meets them.
type orders struct {
	state string
	say   func(format string, a ...any)
	mu    sync.Mutex // held for good by one that hangs
	// unclosed is set as an order of that is met, for the write that met it.
	unclosed atomic.Bool
}

func (o *orders) at(step string) {
	switch o.next(step) {
	case byWait:
	case byUnclosed:
		o.unclosed.Store(true)
		return
	default:
		return
	}
	tick := time.NewTicker(soon)
	defer tick.Stop()
	for range tick.C { // the one write alone
		if _, err := os.Stat(filepath.Join(o.state, goOnFile)); err == nil {
			return
		}
	}
}

// next is how the order that names step has it end, "" for none, once it is
// written down as met. A kill and a hang are done here.
func (o *orders) next(step string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	all, met, err := readOrders(o.state)
	if err != nil {
		o.say("the test's orders: %v", err)
		return ""
	}
	if len(met) >= len(all) || all[len(met)].Step != step {
		return ""
	}
	how := all[len(met)].How
	f, err := os.OpenFile(filepath.Join(o.state, metFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = fmt.Fprintln(f, step)
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		o.say("the step %q could not be written down: %v", step, err)
		return ""
	}
	switch how {
	case byKill:
		err := standin.Note(os.Getpid()).Signal(os.Kill) // it ends here
		o.say("the kill at %q did not end it: %v", step, err)
		select {}
	case byHang:
		select {}
	}
	return how
}

// readOrders is what a case ordered under state, and the steps met so far.
func readOrders(state string) (all []order, met []string, err error) {
	b, err := os.ReadFile(filepath.Join(state, ordersFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, nil, err
	}
	b, err = os.ReadFile(filepath.Join(state, metFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	return all, strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")[:bytes.Count(b, []byte("\n"))], nil
}

// besideEachOther is a folder with the real skein-engine and, as the
// skein-database beside it, this test binary; it is the Engine's path.
func besideEachOther(t *testing.T) string {
	t.Helper()
	bin := isolate.TempDir(t)
	engine := enginetest.Program.Install(t, bin, spec.EngineProgram)
	database := testkit.Program(itself(t)).Install(t, bin, spec.DatabaseProgram)
	if engine != appengine.Beside(database) || database != appengine.DatabaseBeside(engine) {
		t.Fatalf("%s and %s do not lie as the Engine looks for them", engine, database)
	}
	return engine
}

// A gated is a case's Engine, the calls asked of it and the rows it was told
// are stored.
type gated struct {
	home
	program *testkit.Binary
	engine  *testkit.Running
	client  engineclient.Client

	n             int             // the calls, lines and sends asked, each by its number
	allowed       map[string]bool // each call by its id, whether it was let through
	lines         map[string]bool // each history line by its reason, whether it was answered
	sends, counts int             // the sends asked, and those answered
}

// gate runs the Engine at path in a home of its own, where acme is set up
// and has had one call let through, and then gives it the orders.
func gate(t *testing.T, engine string, all ...order) *gated {
	t.Helper()
	g := &gated{home: newHome(t), allowed: map[string]bool{}, lines: map[string]bool{}}
	root := testkit.ShortDir(t)
	env := append(slices.Clone(g.own), "SKEIN_FAKE_TMUX_DIR="+filepath.Join(root, "faketmux"))
	for _, name := range []string{"claude", "superset", "tmux"} {
		env = append(env, "SKEIN_"+strings.ToUpper(name)+"="+standin.Place(t, root, name))
	}
	g.program = testkit.Program(engine).Env(env...)
	g.client = engineclient.AtSocket(g.dirs.State)
	t.Cleanup(func() { // after the Engine's end, which starts it again
		if t.Failed() {
			g.logged(t)
		}
		enginetest.EndDatabase(t, g.dirs.State)
	})
	g.up(t)
	if err := g.client.PutProject(t.Context(), spec.ProjectEntry{Name: "acme", File: fixtures.Roster("acme"), Registered: time.Now()}); err != nil {
		t.Fatal(err)
	}
	g.call(t)
	b, err := json.Marshal(all) //nolint:forbidigo // read by this file's own reader
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(g.dirs.State, ordersFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return g
}

// logged says what the case's skein-databases said.
func (g *gated) logged(t *testing.T) {
	t.Helper()
	logs, _ := filepath.Glob(filepath.Join(g.dirs.State, names.Engine, "database*")) // the pattern is well formed
	for _, path := range logs {
		b, err := os.ReadFile(path)
		t.Logf("%s (%v):\n%s", filepath.Base(path), err, b)
	}
}

// up starts the Engine, and returns once it listens.
func (g *gated) up(t *testing.T) {
	t.Helper()
	p := g.program.StartFor(t, 2*ends) // ended with t
	g.engine = p
	for s := bufio.NewScanner(p.Stderr()); s.Scan(); {
		if strings.Contains(s.Text(), ": listening at ") {
			return
		}
	}
	t.Fatalf("the Engine ended before it listened:\n%s", p.Wait().Out())
}

// ask puts one tool call to the gate as a session's hook does, and is
// whether it is let through.
func (g *gated) ask(t *testing.T, id string) (bool, error) {
	t.Helper()
	ctx, done := context.WithTimeout(t.Context(), callWait)
	defer done()
	a := hookask.Ask(ctx, g.client, hookask.Question{
		Runtime: "claude", Event: hookask.EvPreToolUse, Guard: "gate", ID: id, Started: time.Now(),
		Payload: []byte(`{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}`),
		Env:     hookask.Env{Project: "acme", Agent: "builder-2", Contract: "2"},
	}, hookask.Default())
	if a.Err == nil && a.Answer.Decision != spec.HookAllow {
		return false, fmt.Errorf("the gate answered a plain ls with %q: %s", a.Answer.Decision, a.Answer.Reason)
	}
	return a.Err == nil, a.Err
}

// call asks for a tool call until one is let through, each under an id of
// its own, as a session refused one makes another.
func (g *gated) call(t *testing.T) {
	t.Helper()
	g.until(t, "tool call", func(n int) error {
		id := fmt.Sprintf("call-%d", n)
		ok, err := g.ask(t, id)
		g.allowed[id] = ok
		return err
	})
}

// line writes one history line, and send counts one send, each asked for
// again as another where it is not answered.
func (g *gated) line(t *testing.T) {
	t.Helper()
	g.until(t, "history line", func(n int) error {
		reason := fmt.Sprintf("line-%d", n)
		b, err := json.Marshal(ledger.Line{Machine: "box", At: time.Now(), Project: "acme", Action: ownAction, Reason: reason, By: "test"}) //nolint:forbidigo // a line as its writer sends it
		if err != nil {
			t.Fatal(err)
		}
		err = g.client.RecordLine(t.Context(), "acme", b)
		g.lines[reason] = err == nil
		return err
	})
}

func (g *gated) send(t *testing.T) (before int) {
	t.Helper()
	g.until(t, "send", func(int) (err error) {
		g.sends++
		before, err = g.client.CountSend(t.Context(), spec.SendCount{Project: "acme", Agent: "builder-2", To: "hub", At: time.Now(), Window: time.Hour, Limit: 1000})
		if err == nil {
			g.counts++
		}
		return err
	})
	return before
}

// until asks again until it is answered, within the time a case has.
func (g *gated) until(t *testing.T, what string, ask func(n int) error) {
	t.Helper()
	tick := time.NewTicker(5 * soon)
	defer tick.Stop()
	for end := time.Now().Add(ends); ; <-tick.C {
		g.n++
		err := ask(g.n)
		if err == nil {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("no %s was answered in %s, the last with: %v", what, ends, err)
		}
	}
}

// met waits until n orders are met.
func (g *gated) met(t *testing.T, n int) {
	t.Helper()
	tick := time.NewTicker(soon)
	defer tick.Stop()
	for end := time.Now().Add(ends); ; <-tick.C {
		all, met, err := readOrders(g.dirs.State)
		if err != nil {
			t.Fatal(err)
		}
		if len(met) >= n {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("of the orders %v it met %q alone", all, met)
		}
	}
}

// holds is the gate itself: every call let through is in acme's history as
// allowed, once; every other is not there, or denied in the end, or its id is
// in unheard, whose answer an Engine took with it; and every line and send
// answered is there once, and none twice.
func (g *gated) holds(t *testing.T, unheard ...string) {
	t.Helper()
	g.call(t) // the writes before it are made once it is let through
	g.line(t)
	asked, answered := g.sends, g.counts
	if before := g.send(t); before < answered || before > asked {
		t.Errorf("of %d sends asked and %d answered, %d are counted", asked, answered, before)
	}
	var out bytes.Buffer
	if err := g.client.Ledger(t.Context(), "acme", "", &out); err != nil {
		t.Fatal(err)
	}
	outcomes, lines := map[string][]string{}, map[string]int{}
	for l := range bytes.Lines(out.Bytes()) {
		var line struct {
			Action string `json:"action"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(l, &line); err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		switch line.Action {
		case spec.LedgerDecision:
			outcome, id, _ := strings.Cut(line.Reason, " ")
			outcomes[id] = append(outcomes[id], outcome)
		case ownAction:
			lines[line.Reason]++
		}
	}
	for id, allowed := range g.allowed {
		got := outcomes[id]
		switch {
		case allowed && !slices.Equal(got, []string{spec.DecisionAllow}):
			t.Errorf("%s was let through, and the history has %q of it, want one allow", id, got)
		case !allowed && len(got) > 0 && got[len(got)-1] != spec.DecisionDeny && !slices.Contains(unheard, id):
			t.Errorf("%s was refused, and the history has %q of it", id, got)
		case len(got) > 2:
			t.Errorf("the history has %s more than once: %q", id, got)
		}
	}
	for reason, answered := range g.lines {
		if n := lines[reason]; n > 1 || answered && n == 0 {
			t.Errorf("the history has %s %d times, answered %t", reason, n, answered)
		}
	}
	if t.Failed() {
		t.Logf("the calls %v, the history's %v", g.allowed, outcomes)
	}
}

// The real Engine loses nothing, doubles nothing and lets no call through
// unrecorded where its skein-database is killed at any step of its start or
// of a write, or hangs at one: it starts another, and what was refused
// meanwhile is not in the history as allowed.
//
// What it costs when this fails: a crash of one program has an agent run a
// command that skein's history does not have, or stops every agent for good.
func TestTheEngineLosesNoWriteOfADatabaseEndedAtAnyStep(t *testing.T) {
	t.Parallel()
	engine := besideEachOther(t)
	const first = received + "PutDecision"
	const second = stored + "PutDecision"
	cases := [][]order{ // each hang takes the 30 s after which it is ended, so they come first, side by side
		{{byHang, first}, {byKill, stored + "DenyDecision"}},
		{{byHang, second}, {byKill, received + "DenyDecision"}},
		{{byKill, first}, {byHang, stepGranted}},
		{{byKill, first}, {byHang, process.StepListening}},
	}
	for _, step := range slices.Concat(process.Steps(), []string{stepOpened, stepGranted}) {
		cases = append(cases, []order{{byKill, first}, {byKill, step}}) // the first has it start again
	}
	for _, step := range writeSteps()[2:] {
		cases = append(cases, []order{{byKill, step}})
	}
	for _, all := range cases {
		var name []string
		for _, o := range all {
			name = append(name, o.How+" at "+o.Step)
		}
		t.Run(strings.Join(name, ", then "), func(t *testing.T) {
			t.Parallel()
			g := gate(t, engine, all...)
			g.call(t)
			g.line(t)
			g.send(t)
			g.met(t, len(all))
			g.holds(t)
		})
	}
}

// A skein-database one of whose databases was never closed ends, and the
// Engine has another running, which has every row once: a write that met the
// lost file is sent again and stored by the next one.
//
// What it costs when this fails: a fleet's database, or the machine's,
// answers nothing until a person restarts skein, or what was written
// meanwhile is lost.
func TestTheEngineRunsAnotherWhereACloseNeverReturned(t *testing.T) {
	t.Parallel()
	engine := besideEachOther(t)
	for _, name := range []string{"PutDecision", "CountSend", "SealLine"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := gate(t, engine, order{byUnclosed, received + name})
			before, held, err := databaseclient.Held(g.dirs.State)
			if err != nil || !held {
				t.Fatalf("no skein-database runs: %v", err)
			}
			g.call(t)
			g.line(t)
			g.send(t)
			g.met(t, 1)
			g.holds(t)
			if said, err := refused.Said(g.dirs.State, time.Now(), "machine", "fleet-acme"); err != nil || said != "" {
				t.Errorf("writes were refused, which are not sent again: %s, %v", said, err)
			}
			if after, held, err := databaseclient.Held(g.dirs.State); err != nil || !held || after == before {
				t.Errorf("process %d has the databases after process %d, held %t, %v, want another", after, before, held, err)
			}
		})
	}
}

// A real Engine killed at any step of a guarded call has let none through
// that is not recorded, and the next one, asked the same call again as a
// session's hook does, lets it through and has it stored once.
//
// What it costs when this fails: a kill of the Engine leaves a command an
// agent ran out of skein's history, or in it twice.
func TestTheNextEngineHasEachCallOfAKilledOneOnce(t *testing.T) {
	t.Parallel()
	engine := besideEachOther(t)
	const after = "the call let through"
	for _, step := range []string{received + "PutDecision", stored + "PutDecision", after} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			var all []order
			if step != after {
				all = []order{{byWait, step}}
			}
			g := gate(t, engine, all...)
			const id = "the-cut-call"
			answered := make(chan bool, 1)
			go func() {
				ok, _ := g.ask(t, id) // refused, where the Engine is killed first
				answered <- ok
			}()
			if step == after {
				g.allowed[id] = <-answered
			} else {
				g.met(t, len(all))
			}
			if err := g.engine.Kill(); err != nil {
				t.Fatal(err)
			}
			g.engine.Wait()
			if step != after {
				g.allowed[id] = <-answered
				if g.allowed[id] {
					t.Error("the call was let through before its decision was answered")
				}
			}
			if err := os.WriteFile(filepath.Join(g.dirs.State, goOnFile), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			g.up(t)
			g.holds(t, id)
			if ok, err := g.ask(t, id); !ok {
				t.Fatalf("the next Engine, asked the same call: %v", err)
			}
			g.allowed[id] = true
			g.line(t)
			g.send(t)
			g.holds(t)
		})
	}
}
