package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/cmd/internal/wire"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/registry"
	skeinui "github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The loops run in the Engine only where the switch says inside; a value
// that is neither is said, and runs none.
//
// What it costs when this fails: a machine that never asked for it runs
// every project's loop in the one process that answers its tool calls.
func TestTheLoopsRunInTheEngineOnlyWhereTheSwitchSaysInside(t *testing.T) {
	t.Parallel()
	for v, want := range map[string]struct{ on, refused bool }{"": {}, "inside": {on: true}, "1": {refused: true}, "outside": {refused: true}} {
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
	con, lines, watchLog := cmd.Console(), cmd.Lines, cmd.WatchLog
	t.Cleanup(func() {
		registry.Up, cmd.RunEngine, hook.Engine, hook.Traces = up, runs, asks, traces
		cmd.SetConsole(con)
		cmd.Lines, cmd.WatchLog = lines, watchLog
		spec.RegisterProjectRows(projectfake.At) // as TestMain wires it
		ledger.Use(&ledger.Memory{})
	})
	t.Cleanup(spec.RegisterEvents(nil))
	t.Cleanup(spec.RegisterHolds(nil))
	t.Cleanup(spec.RegisterTranscripts(transcript.Reader{}))
}

// What the Engine wires for itself stands over what the commands' wiring,
// called first, left: nothing left can start an Engine, ask one from a
// hook's answer or take the process's streams, and the ledger and events
// are this process's own rows.
//
// What it costs when this fails: an Engine that is stopping starts a second
// one, every round reads each agent's whole transcript again, a hook's answer
// waits on the door it is answered behind, or one fleet's log takes every
// line the Engine says.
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
	state, rows := isolate.TempDir(t), &ownRows{}
	logs := &loopLogs{state: state, errw: io.Discard}
	t.Cleanup(func() { _ = logs.close() })

	loopsWiring{commands: commands, getenv: func(string) string { return "" }, state: state, machine: "box", rows: rows, logs: logs, say: t.Logf}.wire()

	if !given.Loops || given.Hook() {
		t.Errorf("the commands were wired for %+v, want a program that runs loops and answers no hook", given)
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

// The program with the switch on starts with the loops wired and says so,
// answers, and stops on a signal with code 0, as it does without.
//
// What it costs when this fails: the switch ends every Engine it is set for
// as it starts, and every tool call on the machine is refused.
func TestTheEngineStartsWithItsLoopsWired(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	p, err := b.Env(loopsEnv + "=" + loopsInside).Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, before := listened(t, p, bufio.NewScanner(p.Stderr()))
	if want := "skein-engine: " + loopsEnv + "=" + loopsInside + ": the fleets' loops are wired in this process"; !slices.Contains(before, want) {
		t.Errorf("before it listened it said %q, want %q among it", before, want)
	}
	if err := engineclient.At(filepath.Join(home, "s", "skein")).Up(ctx); err != nil {
		t.Errorf("the Engine with its loops wired does not answer: %v", err)
	}
	if err := p.Interrupt(); err != nil {
		t.Fatal(err)
	}
	if r := p.Wait(); r.Code != 0 {
		t.Errorf("a signal: code %d, want 0:\n%s", r.Code, r.Out())
	}
}
