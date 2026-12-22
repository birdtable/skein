package main

import (
	"bufio"
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/registry"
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

// What the Engine wires for itself stands over what the commands' wiring
// left, and nothing left can start an Engine or ask one from a hook's answer.
//
// What it costs when this fails: an Engine that is stopping starts a second
// one, or every round reads each agent's whole transcript again.
func TestTheEnginesOwnWiringStandsOverTheCommands(t *testing.T) { //nolint:paralleltest // serial: it sets the process's wiring
	up, runs, asks, traces := registry.Up, cmd.RunEngine, hook.Engine, hook.Traces
	t.Cleanup(func() {
		registry.Up, cmd.RunEngine, hook.Engine, hook.Traces = up, runs, asks, traces
		spec.RegisterProjectRows(projectfake.At) // as TestMain wires it
	})
	registry.Up = func(context.Context, paths.Dirs) error { return nil }
	cmd.RunEngine = func(string, string, []string) (spec.EngineStarted, error) { return spec.EngineStarted{}, nil }
	hook.Engine = func(paths.Dirs) spec.EngineHook { return nil }
	hook.Traces = func(string) spec.EngineTraces { return nil }
	t.Cleanup(spec.RegisterTranscripts(transcript.Reader{}))

	wireOwn("box")

	if registry.Up != nil || cmd.RunEngine != nil {
		t.Error("a way to start an Engine is left wired inside the Engine")
	}
	if hook.Engine != nil || hook.Traces != nil {
		t.Error("a hook's answer in the Engine is left a way to ask the Engine")
	}
	got, err := spec.WiredTranscripts()
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := got.(transcript.Reader); !ok || r.Rises == nil {
		t.Errorf("the transcripts are read by %#v, want the Engine's reader, which keeps each one's rise", got)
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
