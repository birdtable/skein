package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type lastHookReads struct {
	spec.EngineReads
	rows []spec.LastHook
}

func (r lastHookReads) LastHooks(context.Context, spec.LastHooksAsk) ([]spec.LastHook, error) {
	return r.rows, nil
}

// Contexts reads no agent's context: the fleet's read asks it, and this case is about the hooks.
func (lastHookReads) Contexts(context.Context, spec.ContextsAsk) ([]spec.ContextReading, error) {
	return nil, nil
}

// With a turn's start dropped, the Engine's rows still end at the turn
// before it. The unsent file the hook keeps for the failed send keeps those
// rows from being read, so the list's busy stands and the park is refused.
//
// What it costs when this fails: a park closes an agent mid turn.
func TestAParkIsRefusedWhileATurnsStartHasNoRow(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "busy"})
	dryRun(t, true)
	noGates(t)
	var rows []spec.LastHook
	swap(t, &EngineReads, func(string) spec.EngineReads { return lastHookReads{rows: rows} })
	park := func() (string, int) {
		return capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
	}
	const session = "11111111-1111-4111-8111-111111111110" // the fake list's one session
	rows = []spec.LastHook{{Session: session, Agent: "builder", Kind: contract.HookTurnEnd, At: fleetNow()}}
	if out, code := park(); code != 0 || !strings.Contains(out, "would pause") {
		t.Fatalf("the control, the rows read: exit %d\n%s", code, out)
	}
	if _, err := unsent.Hold(envDirs(t).State, unsent.Filled(spec.SpoolEvent{Project: "acme", Session: session, Kind: contract.HookTurnStart, Src: "hook"})); err != nil {
		t.Fatal(err)
	}
	if out, code := park(); code != ending.Code(ending.Refused) || !strings.Contains(out, "not idle at its prompt") {
		t.Errorf("with the start unsent: exit %d\n%s", code, out)
	}
}
