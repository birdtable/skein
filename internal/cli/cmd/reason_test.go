package cmd

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// causeOf runs f as a run of its own, and is the cause it named, by its
// ending or as it returned, with its exit code and what it printed.
func causeOf(t *testing.T, f func() int) (reasons.Token, int, string) {
	t.Helper()
	ended, cause := ui.Ended.Load(), ui.Cause.Load()
	t.Cleanup(func() { ui.Ended.Store(ended); ui.Cause.Store(cause) })
	ui.Ended.Store(nil)
	ui.Cause.Store("")
	out, code := capture(t, f)
	if e := ui.Ended.Load(); e != nil && e.Reason() != "" {
		return e.Reason(), code, out
	}
	return ui.Cause.Load(), code, out
}

// The token an apply's ending names reaches the caller's terminal through
// the Engine's worker, as its closing words' third line; words from a
// worker that sent none name none. A plan the worker found the fleet moved
// under is fleet_moved, whose retry is safe as its sentence says.
//
// What it costs when this fails: a start the worker applied that queued or
// failed ends without its cause, where the command's own apply names it, or
// a script is told no retry helps beside a line that says to run it again.
func TestTheWorkersAnswerCarriesItsToken(t *testing.T) { //nolint:paralleltest // serial: capture swaps os.Stdout, and ui.Ended is the run's
	for _, c := range []struct {
		reason string
		want   reasons.Token
	}{
		{"started 0, 1 queued\nskein fleet start --apply --watch\nqueued", reasons.CauseQueued},
		{"1 of 1 actions failed; each is in the ledger\n\nstart_failed", reasons.CauseStartFailed},
		{"started 0, 1 queued\nskein fleet start --apply --watch", ""},
	} {
		words := spec.EngineAction{Action: closingMark + "stopped at", Outcome: spec.EngineActionDone, Reason: c.reason}
		if got, _, _ := causeOf(t, func() int { return applied(spec.EngineApplied{Actions: []spec.EngineAction{words}}) }); got != c.want {
			t.Errorf("words %q ended on the token %q, want %q", c.reason, got, c.want)
		}
	}
	moved := spec.EngineApplied{Code: ending.Code(ending.NotReady), Replan: []string{"the fleet moved since this plan, so nothing was applied: run it again"},
		Actions: []spec.EngineAction{{Action: "start", Outcome: spec.EngineActionRefused, Reason: "it ended not ready"}}}
	if got, code, out := causeOf(t, func() int { return applied(moved) }); got != reasons.CauseFleetMoved || code != ending.Code(ending.NotReady) || !strings.Contains(out, "run it again") {
		t.Errorf("a moved plan: the token %q, exit %d\n%s", got, code, out)
	}
}

// A run that queued starts names the queue as its cause, so its last line
// says so though it exits 0 (design frame 8.3).
//
// What it costs when this fails: a script cannot tell a start that queued
// from one that started without reading --json.
func TestAQueuedStartNamesTheQueue(t *testing.T) {
	t.Parallel()
	if got := heldEnding(2, 1).Reason(); got != reasons.CauseQueued {
		t.Errorf("a queue names %q, want %q", got, reasons.CauseQueued)
	}
}

// A plan that only holds starts back exits 1 over the queue and says so, in
// both its forms; one with a start to make, a start refused or a changed key
// names no cause of its own.
//
// What it costs when this fails: a script reads "failed" of a plan nothing is
// wrong with, or waits for room where a person has something to mend.
func TestAPlanThatOnlyQueuesNamesTheQueue(t *testing.T) { //nolint:paralleltest // serial: capture swaps os.Stdout
	acts := func(do ...string) plan.Plan {
		p := plan.Plan{}
		for _, d := range do {
			p.Actions = append(p.Actions, plan.Action{Do: d})
		}
		return p
	}
	changed := acts(plan.Queued)
	changed.Changes = []plan.KeyChange{{}}
	for what, c := range map[string]struct {
		p    plan.Plan
		want reasons.Token
	}{
		"one queued":               {acts(plan.Queued), reasons.CauseQueued},
		"queued, waiting and left": {acts(plan.Leave, plan.Queued, plan.Wait), reasons.CauseQueued},
		"queued beside a start":    {acts(plan.Queued, plan.Start), ""},
		"queued beside a refusal":  {acts(plan.Queued, plan.Refused), ""},
		"queued beside a block":    {acts(plan.Queued, plan.Blocked), ""},
		"queued, and a key moved":  {changed, ""},
		"nothing held":             {acts(plan.Leave), ""},
	} {
		if got := planCause(c.p); got != c.want {
			t.Errorf("%s names %q, want %q", what, got, c.want)
		}
	}
	second := strings.Replace(parkRoster, "cap = 2", "cap = 1", 1) + "\n[[agent]]\nname     = \"builder-2\"\nrole     = \"builder\"\nrepo     = \"me/acme\"\nworktree = \"builder-2\"\n"
	p := newProject(t, second)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "busy"})
	for _, asJSON := range []bool{false, true} {
		got, code, out := causeOf(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file, JSON: asJSON}) })
		if got != reasons.CauseQueued || code != ending.Code(ending.Failed) {
			t.Errorf("a full fleet's plan, json %t: the token %q, exit %d, want queued and 1\n%s", asJSON, got, code, out)
		}
	}
}

// A command that asks before it acts, run where nobody can answer, names that
// as its cause, beside the line that answers in advance.
//
// What it costs when this fails: a script told only "usage" takes a missing
// yes for a line it typed wrong.
func TestAQuestionNobodyCanAnswerNeedsAYes(t *testing.T) { //nolint:paralleltest // serial: capture swaps os.Stdout, and ui.Cause is the run's
	got, code, out := causeOf(t, func() int { return needsYes("a prune", "skein prune --yes") })
	if got != reasons.CauseNeedsYes || code != ending.Code(ending.Usage) || !strings.Contains(out, "skein prune --yes") {
		t.Errorf("the token %q, exit %d, want needs_yes and 2, naming the line:\n%s", got, code, out)
	}
}

// What an error says of the Engine is the cause it names, wrapped as the
// door wraps it, and anything else names none. For a Command the Engine may
// have taken, a cause that calls a retry safe is left out.
//
// What it costs when this fails: a run the Engine being down failed says
// only "not_ready", or a Command that may yet apply is called safe to run
// again.
func TestAnEnginesErrorIsItsCause(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err        error
		want, sent reasons.Token
	}{
		{fmt.Errorf("dial: %w", spec.ErrEngineDown), reasons.CauseEngineDown, reasons.CauseEngineDown},
		{fmt.Errorf("%w: engine 3, skein 4", spec.ErrDoorMismatch), reasons.CauseDoorMismatch, reasons.CauseDoorMismatch},
		{fmt.Errorf("asking the Engine: %w", spec.ErrEngineSlow), reasons.CauseEngineSlow, ""},
		{fmt.Errorf("asking the Engine: %w", spec.ErrEngineRestarting), reasons.CauseEngineRestarting, ""},
		{errors.New("the answer was cut off"), "", ""},
		{nil, "", ""},
	} {
		if got := engineCause(c.err); got != c.want {
			t.Errorf("engineCause(%v) = %q, want %q", c.err, got, c.want)
		}
		if got := sentCause(c.err); got != c.sent {
			t.Errorf("sentCause(%v) = %q, want %q", c.err, got, c.sent)
		}
	}
}

// A stop the worker refused names unsaved work where R3 refused it, one
// agent's stop and the fleet's alike, and no other refusal does: an agent
// that runs another session by then is only refused. A stop that went on by
// itself past an Engine that was down does not name the Engine.
//
// What it costs when this fails: a script saves work that was never unsaved
// and stops again, for ever, or starts an Engine that was not the trouble.
func TestAStopNamesUnsavedWorkForItAlone(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and the clock
	const r3, other = "left running: 1 changed path not committed (R3)", "now runs session 2222, not 1111, which was asked to stand down: nothing is closed"
	asked := strings.Join([]string{askedIt, "11111111-1111-4111-8111-111111111110", "n1", "operator"}, "\n")
	refused := func(reason string) func() (spec.EngineApplied, bool) {
		return func() (spec.EngineApplied, bool) {
			return spec.EngineApplied{Code: ending.Code(ending.Refused), Actions: []spec.EngineAction{{Action: "it " + reason, Outcome: spec.EngineActionRefused, Reason: reason}}}, true
		}
	}
	one := newProject(t, stopRoster)
	dryRun(t, false)
	tick(t)
	stop := func(d *fakeDoor, o StopOptions) (reasons.Token, int, string) {
		swap(t, &EngineDoor, func(string) spec.EngineDoor { return d })
		return causeOf(t, func() int { return Stop(o) })
	}
	name := StopOptions{File: one.file, Name: "builder", Wait: settleWait}
	fleet := StopOptions{File: one.file, All: true, Wait: settleWait}
	team := func(closed func() (spec.EngineApplied, bool)) *fakeDoor {
		return &fakeDoor{applied: func(c spec.EngineCommand) (spec.EngineApplied, bool) {
			if c.Args[argStep] == stepClose {
				return closed()
			}
			return spec.EngineApplied{Actions: []spec.EngineAction{{Action: "asked builder to stand down", Outcome: spec.EngineActionDone, Reason: "builder\n" + asked}}}, true
		}}
	}
	for what, c := range map[string]struct {
		door *fakeDoor
		o    StopOptions
		want reasons.Token
	}{
		"one agent, unsaved":         {agentStopDoor(asked, refused(r3)), name, reasons.CauseUnsavedWork},
		"one agent, another session": {agentStopDoor(asked, refused(other)), name, ""},
		"the fleet, unsaved":         {team(refused(r3)), fleet, reasons.CauseUnsavedWork},
		"the fleet, another session": {team(refused(other)), fleet, ""},
	} {
		if got, code, out := stop(c.door, c.o); got != c.want || code != ending.Code(ending.Refused) {
			t.Errorf("%s: the token %q, exit %d, want %q and 5\n%s", what, got, code, c.want, out)
		}
	}
	if got, code, out := stop(&fakeDoor{applyErr: spec.ErrEngineDown}, name); got != "" || code != 0 {
		t.Errorf("past an Engine that is down: the token %q, exit %d\n%s", got, code, out)
	}
	if got, code, _ := stop(&fakeDoor{}, StopOptions{File: one.file}); got != reasons.CauseNoName || code != ending.Code(ending.Usage) {
		t.Errorf("a stop of nobody: the token %q, exit %d", got, code)
	}
}

// A park refused because its agent is mid turn or waits for an answer says
// not_idle, which a later try can get past; one of an agent that does not
// run says no such thing.
//
// What it costs when this fails: a script waits for an agent that will
// never be idle, or gives up on one that is about to be.
func TestARefusedParkSaysWhetherToTryAgain(t *testing.T) { //nolint:paralleltest // serial: capture swaps os.Stdout
	for st, want := range map[string]reasons.Token{"busy": reasons.CauseNotIdle, "waiting": reasons.CauseNotIdle, "": ""} { //nolint:paralleltest // serial: capture swaps os.Stdout
		t.Run("state "+st, func(t *testing.T) {
			p := newProject(t, parkRoster)
			dryRun(t, false)
			if st != "" {
				p.worktree(t, "builder")
				p.fake.Hold("acme", "builder")
				p.session(t, map[string]string{"builder": st})
			}
			got, code, out := causeOf(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
			if got != want || code != ending.Code(ending.Refused) {
				t.Errorf("the token %q, exit %d, want %q and 5\n%s", got, code, want, out)
			}
		})
	}
}
