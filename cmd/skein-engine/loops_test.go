package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/cmd/internal/wire"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/registry"
	skeinui "github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// The loops run in the Engine unless the switch says worker; a value that is
// neither is said, and they run in it too.
//
// What it costs when this fails: a machine holds a process, with its own
// heap and wake-ups, for every fleet on it, or the switch that brings the
// processes back for a comparison does nothing.
func TestTheLoopsRunInTheEngineUnlessTheSwitchSaysWorker(t *testing.T) {
	t.Parallel()
	for v, want := range map[string]struct{ on, refused bool }{"": {on: true}, "inside": {on: true}, "worker": {}, "1": {on: true, refused: true}, "outside": {on: true, refused: true}} {
		on, err := runsLoops(func(k string) string { return map[string]string{loopsEnv: v}[k] })
		if on != want.on || (err != nil) != want.refused {
			t.Errorf("%s=%q: on %t, %v; want on %t, refused %t", loopsEnv, v, on, err, want.on, want.refused)
		}
	}
}

// keepWiring puts the process's wiring a loop's sets back as t ends.
func keepWiring(t *testing.T) {
	t.Helper()
	up, runs, asks, traces := registry.Up, cmd.RunEngine, hook.Engine, hook.Traces
	con, lines, watchLog, ended := cmd.Console(), cmd.Lines, cmd.WatchLog, cmd.LoopRounds
	t.Cleanup(func() {
		registry.Up, cmd.RunEngine, hook.Engine, hook.Traces = up, runs, asks, traces
		cmd.SetConsole(con)
		cmd.Lines, cmd.WatchLog, cmd.LoopRounds = lines, watchLog, ended
		spec.RegisterProjectRows(projectfake.At) // as TestMain wires it
		ledger.Use(&ledger.Memory{})
	})
	t.Cleanup(func() { environ.MustBeCarried()() })
	t.Cleanup(spec.RegisterEvents(nil))
	t.Cleanup(spec.RegisterHolds(nil))
	t.Cleanup(spec.RegisterTranscripts(transcript.Reader{}))
}

// What the Engine wires for itself stands over what the commands' wiring,
// called first, left: nothing left can start an Engine, ask one from a
// hook's answer or take the process's streams, the ledger and events are
// this process's own rows, and a round's end is told to its rest.
//
// What it costs when this fails: an Engine that is stopping starts a second
// one, every round reads each agent's whole transcript again, a hook's answer
// waits on the door it is answered behind, one fleet's log takes every line
// the Engine says, work that lost its fleet runs in the Engine's own home
// and account, or the Engine never stops by itself.
func TestTheEnginesOwnWiringStandsOverTheCommands(t *testing.T) { //nolint:paralleltest // serial: it sets the process's wiring
	keepWiring(t)
	var given wire.Program
	commands := func(p wire.Program) {
		given = p
		registry.Up = func(context.Context, paths.Dirs) error { return nil }
		cmd.RunEngine = func(string, string, []string) (spec.EngineStarted, error) { return spec.EngineStarted{}, nil }
		hook.Engine = func(paths.Dirs) spec.EngineHook { return nil }
		hook.Traces = func(string) spec.EngineTraces { return nil }
		cmd.WatchLog = func(string) func() { t.Error("a loop took the process's streams"); return func() {} }
		spec.RegisterTranscripts(transcript.Reader{})
		spec.RegisterEvents(func(string) spec.EventSource { return nil })
	}
	state, rows, rounds := isolate.TempDir(t), &ownRows{}, &loopRounds{}
	logs := &loopLogs{state: state, errw: io.Discard}
	t.Cleanup(func() { _ = logs.close() })

	loopsWiring{commands: commands, getenv: func(string) string { return "" }, skein: "/opt/skein", state: state, machine: "box", rows: rows, logs: logs, rounds: rounds, say: t.Logf}.wire()

	if !given.Loops || given.Hook() || given.Skein != "/opt/skein" {
		t.Errorf("the commands were wired for %+v, want a program that runs loops, answers no hook and names the skein beside it", given)
	}
	if registry.Up != nil || cmd.RunEngine != nil {
		t.Error("a way to start an Engine is left wired inside the Engine")
	}
	if hook.Engine != nil || hook.Traces != nil {
		t.Error("a hook's answer in the Engine is left a way to ask the Engine")
	}
	if got, err := spec.WiredTranscripts(); err != nil {
		t.Error(err)
	} else if r, ok := got.(transcript.Reader); !ok || r.Rises == nil {
		t.Errorf("the transcripts are read by %#v, want the Engine's reader, which keeps each one's rise", got)
	}
	if got, err := spec.WiredEvents(state); err != nil || got != spec.EventSource(rows) {
		t.Errorf("the events are read from %#v, %v; want this process's own rows", got, err)
	}
	if cmd.Console().DryRun() {
		t.Error("the loops' session is a dry run, which a round refuses")
	}
	cmd.WatchLog("watch.log")()
	cmd.LoopRounds("acme", &engine.Rounds{Now: time.Now}).Start("a round's").End()
	if r, ok := rounds.of("acme"); !ok || r.Why != "a round's" {
		t.Errorf("acme's last round as the Engine's rest reads it: %+v, %t; want the one its loop told", r, ok)
	}
	if _, err := environ.From(t.Context()); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("work that carries no environment: %v, want it refused", err)
	}
}

// A fleet's worker inside is the loop, in place of the program, with the
// environment, log and pauses a worker process has. What its calls recorded
// is sent as it ends, a panic's end too, under a context that has not ended.
//
// What it costs when this fails: the switch still starts a process for each
// fleet, or the last minute of outside calls is missing from doctor --edges
// each time a loop ends.
func TestAFleetsWorkerInsideIsTheLoop(t *testing.T) {
	t.Parallel()
	state := filepath.Join(string(filepath.Separator), "s")
	acme := spec.Fleet{Name: "acme", File: filepath.Join(string(filepath.Separator), "acme", "skein.toml")}
	ended := errors.New("the loop ended")
	var did []string
	loop := func(_ context.Context, f spec.Fleet) error {
		if did = append(did, "loop "+f.Name); len(did) > 2 {
			panic("a round's fault")
		}
		return ended
	}
	w := inside(workers(paths.Dirs{State: state}, "skein", []string{"HOME=/h"}, nil), loop, func(ctx context.Context) {
		if ctx.Err() != nil {
			t.Error("the calls are sent under a context that has ended")
		}
		did = append(did, "flush")
	}, &loopRounds{})
	if w.Program != "" || w.Args != nil {
		t.Errorf("a worker inside still has the program %q", w.Program)
	}
	if env := w.Env(acme); !slices.Contains(env, fleetVar+"=acme") || w.Log == nil || w.Every != workersMost || w.Grace != workerGrace {
		t.Errorf("a worker inside lost what a process has: environment %q, %+v", env, w)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel() // as the Engine ends one
	if err := w.Inside(ctx, acme); !errors.Is(err, ended) {
		t.Errorf("the loop's end: %v, want its own error", err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("a loop's panic was taken for its end")
			}
		}()
		_ = w.Inside(ctx, acme)
	}()
	if want := []string{"loop acme", "flush", "loop acme", "flush"}; !slices.Equal(did, want) {
		t.Errorf("it did %q, want %q", did, want)
	}
}

// A hook's answer in a process that runs the loops reads this engine's own
// environment for what the fleet's does not name: a request carries none.
//
// What it costs when this fails: with the switch on, a guard finds no git on
// any PATH and can't read the repo it guards.
func TestAnAnswerBesideTheLoopsHasTheEnginesEnvironment(t *testing.T) {
	t.Parallel()
	var path string
	answers := answersIn([]string{"PATH=/opt/acme/bin"}, func(ctx context.Context, _ spec.HookAsk, _ spec.Fleet, _ process.PutEvent, _ spec.BindingRows) (spec.HookAnswer, error) {
		e, err := environ.From(ctx)
		path = e.Get("PATH")
		return spec.HookAnswer{Exit: 2}, err
	})
	a, err := answers(context.Background(), spec.HookAsk{}, spec.Fleet{}, nil, nil) // a request's context, which carries nothing
	if err != nil || a.Exit != 2 || path != "/opt/acme/bin" {
		t.Errorf("answered %+v, %v with PATH %q; want the answer, with the Engine's", a, err, path)
	}
}

// Each fleet's lines go to its own watch log, stamped, and none to another's
// or to the Engine's stream; a second round's session adds to the same file.
//
// What it costs when this fails: a person reading one project's log reads
// another's rounds, or a round's lines are nowhere.
func TestEachFleetsLoopWritesItsOwnLog(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	var engine bytes.Buffer
	logs := &loopLogs{state: state, errw: &engine}
	for _, fleet := range []string{"acme", "tidy", "acme"} {
		s := logs.session(fleet)
		s.Log("%s's round", fleet)
		skeinui.WarnOn(s, "%s's warning", fleet)
	}
	if err := logs.close(); err != nil {
		t.Fatal(err)
	}
	for fleet, want := range map[string]struct {
		rounds int
		other  string
	}{"acme": {2, "tidy"}, "tidy": {1, "acme"}} {
		b, err := os.ReadFile(filepath.Join(state, fleet, watchLog))
		if err != nil {
			t.Fatal(err)
		}
		got := string(b)
		if strings.Count(got, fleet+"'s round") != want.rounds || strings.Count(got, fleet+"'s warning") != want.rounds || strings.Contains(got, want.other) {
			t.Errorf("%s's log is not its %d rounds alone:\n%s", fleet, want.rounds, got)
		}
	}
	if engine.Len() != 0 {
		t.Errorf("the Engine's stream took a fleet's lines:\n%s", engine.String())
	}
}

// keptRows is a fleet's database as this process reaches it: its ledger's
// lines and its events. What a case does not use is nil, and panics.
type keptRows struct {
	door.Rows
	lines  []string
	events []spec.SpoolEvent
	err    error
}

func (k *keptRows) RecordLine(_ context.Context, _ string, line []byte) error {
	k.lines = append(k.lines, string(line))
	return k.err
}

func (k *keptRows) LedgerAfter(_ context.Context, _ string, after uint64, w io.Writer) error {
	_, err := io.WriteString(w, strings.Join(k.lines[after:], "\n"))
	return err
}

func (k *keptRows) EventsOfKind(context.Context, string, string, time.Time, time.Time) ([]spec.SpoolEvent, error) {
	return k.events, k.err
}

// The ledger and the events are the fleet's own database in this process:
// a line is written there and read back, a read makes no database, and rows
// that can't be read are unread, never none.
//
// What it costs when this fails: a loop in the Engine loses its ledger
// lines, or reads a database it could not open as a project where nothing
// happened.
func TestTheLedgerAndEventsAreReachedInThisProcess(t *testing.T) {
	t.Parallel()
	r, ctx, now := &ownRows{}, t.Context(), time.Now()
	if err := r.RecordLine(ctx, "acme", []byte("{}")); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("a line before the rows are handed over: %v, want the Engine not up", err)
	}
	if got, err := r.Between("acme", now, now); err != nil || len(got.Unread) != 1 {
		t.Errorf("events before the rows are handed over: %+v, %v; want them unread", got, err)
	}

	acme := &keptRows{events: []spec.SpoolEvent{{ID: "e1"}}}
	r.hand(func(_ context.Context, fleet string, write bool) (door.Rows, error) {
		if fleet == "acme" {
			return acme, nil
		}
		if write {
			t.Errorf("a read of %s asked for a database to be made", fleet)
		}
		return nil, nil //nolint:nilnil // as process.Fleets' Ledger says a fleet with no database
	})
	if err := r.RecordLine(ctx, "acme", []byte("one")); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := r.LedgerPicked(ctx, "acme", "box", spec.LedgerPick{}, &out); err != nil || out.String() != "one" {
		t.Errorf("the ledger read back: %q, %v; want its line", out.String(), err)
	}
	if got, err := r.OfKind("acme", "turn.start", now, now); err != nil || len(got.Events) != 1 || len(got.Unread) != 0 {
		t.Errorf("acme's events: %+v, %v; want its one", got, err)
	}
	if got, err := r.Between("tidy", now, now); err != nil || len(got.Events)+len(got.Unread) != 0 {
		t.Errorf("the events of a fleet with no database: %+v, %v; want none", got, err)
	}
	if err := r.Ledger(ctx, "tidy", "box", io.Discard); err != nil {
		t.Errorf("the ledger of a fleet with no database: %v, want no line", err)
	}
	acme.err = errors.New("the store is closed")
	if got, err := r.Between("acme", now, now); err != nil || len(got.Unread) != 1 {
		t.Errorf("events that can't be read: %+v, %v; want them unread", got, err)
	}
}

// The program with no switch set works for a fleet it owns in its own
// process: the loop's first round is in the fleet's watch log and its line in
// the fleet's ledger, and no worker's program is there to have done it. It
// answers meanwhile, and stops on a signal with code 0.
//
// What it costs when this fails: every Engine ends as it starts, and every tool call on the machine is refused, or its fleets
// are owned and nobody works for them.
func TestTheEngineRunsAFleetsLoopInside(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte(noAgents(home)), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	p, err := b.Env(loopsInsideEnv(t, home)...).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); p.Wait() })
	addr, _ := listened(t, p, bufio.NewScanner(p.Stderr()))
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}

	state := stateIn(t, home)
	var log []byte
	var lines strings.Builder
	round := func() bool {
		log, _ = os.ReadFile(filepath.Join(state, "acme", watchLog)) // not there until the loop's first line
		lines.Reset()
		err := engineclient.AtSocket(state).Ledger(ctx, "acme", event.LocalMachine(), &lines)
		return err == nil && strings.Contains(string(log), "plan acme") && strings.Contains(lines.String(), `"`+ledger.Watch+`"`)
	}
	for !round() {
		select {
		case <-ctx.Done():
			crash, _ := os.ReadFile(filepath.Join(state, "acme", crashLog)) // none where nothing panicked
			t.Fatalf("no round of acme's loop within a minute; its log:\n%s\nits ledger:\n%s\nits crash log:\n%s", log, lines.String(), crash)
		case <-time.After(50 * time.Millisecond):
		}
	}
	if err := engineclient.At(state).Up(ctx); err != nil {
		t.Errorf("the Engine with a loop inside does not answer: %v", err)
	}
	if err := p.Interrupt(); err != nil {
		t.Fatal(err)
	}
	if r := p.Wait(); r.Code != 0 {
		t.Errorf("a signal: code %d, want 0:\n%s", r.Code, r.Out())
	}
}

// A round of a loop in this program starts an agent as skein does: the
// session's hooks, its gh and its setup run skein, the program beside this
// one, and never this one, which takes no arguments.
//
// What it costs when this fails: every agent a round starts has hooks that
// end with a usage error, so none is briefed, bound or guarded, or no round
// starts an agent at all.
func TestALoopInTheEngineStartsAnAgentWithSkeinsHooks(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte(noAgents(home)+"hub = { kind = \"lead\", repo = \"me/acme\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	clitest.Pushed(t, filepath.Join(home, "fleet", "agents", "hub"))
	// skein's own plugin, as its setup --apply writes it: this engine's, by its own path, is nowhere
	skein := beside(program.Path())
	sum := sha256.Sum256([]byte(skein))
	files, err := claude.Plugin{}.PluginFiles(hook.Plugin(skein))
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		path := filepath.Join(foldersIn(t, placed(map[string]string{"HOME": home, "XDG_DATA_HOME": filepath.Join(home, "d")})).Data, "plugins", "claude-"+hex.EncodeToString(sum[:])[:12], name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	// git asks this folder, which holds no repo, where it would ask the remote
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[url \"file://"+filepath.ToSlash(isolate.TempDir(t))+"/\"]\n\tinsteadOf = https://github.com/\n\tinsteadOf = git@"+"github.com:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := b.Env(loopsInsideEnv(t, home)...).Env("CLAUDE_CONFIG_DIR="+clitest.SignedIn(t, isolate.TempDir(t)), "XDG_DATA_HOME="+filepath.Join(home, "d"),
		"SKEIN_GH=/nonexistent/gh", "SKEIN_HATCH="+standin.Place(t, home, "hatch"), "SKEIN_CSWAP_DIR="+filepath.Join(home, "no-switcher")).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); p.Wait() })
	addr, _ := listened(t, p, bufio.NewScanner(p.Stderr()))
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}
	state := stateIn(t, home)
	var lines strings.Builder
	for !strings.Contains(lines.String(), `"action":"started"`) && !strings.Contains(lines.String(), `"reason":"start: `) {
		select {
		case <-ctx.Done():
			log, _ := os.ReadFile(filepath.Join(state, "acme", watchLog)) // none where no round was made
			t.Fatalf("no line of hub's within a minute; acme's log:\n%s\nits ledger:\n%s", log, lines.String())
		case <-time.After(50 * time.Millisecond):
		}
		lines.Reset()
		if err := engineclient.AtSocket(state).Ledger(ctx, "acme", event.LocalMachine(), &lines); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(lines.String(), `"action":"started"`) {
		log, _ := os.ReadFile(filepath.Join(state, "acme", watchLog))
		t.Errorf("hub was not started; acme's ledger:\n%s\nits log:\n%s", lines.String(), log)
	}
}

// loopsInsideEnv is no switch, so the loops inside, with a stand-in under home
// for each program a round reads, never the machine's own, and the fake tmux's
// folder: without it its list is an error, which is unread and stops the plan.
func loopsInsideEnv(t *testing.T, home string) []string {
	t.Helper()
	env := []string{loopsEnv + "=", "SKEIN_FAKE_TMUX_DIR=" + filepath.Join(home, "faketmux")}
	for _, program := range []string{"claude", "superset", "tmux"} {
		env = append(env, "SKEIN_"+strings.ToUpper(program)+"="+standin.Place(t, home, program))
	}
	return env
}

// noAgents is a roster with no agent, its home under home, so a round of it
// starts none.
func noAgents(home string) string {
	return fmt.Sprintf("project = \"acme\"\nskein = \"0.1\"\nhome = '%s'\nlauncher = \"tmux\"\ncap = 1\n\n[agents]\n", filepath.Join(home, "fleet"))
}
