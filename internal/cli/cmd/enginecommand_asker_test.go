package cmd

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// Two fleets' Commands applied side by side in one process are each asked
// by the caller its own context names: an agent's start of another and its
// --past-limit are refused by that agent's name, with nothing of the
// process's saying who asks. One whose context names no caller is refused
// in a process of several fleets, and is not taken for a person's.
//
// What it costs when this fails: an agent starts, stops or lifts the limit
// for any agent of the fleet by asking through the Engine, as a person may.
func TestACommandsCallerIsReadFromItsContext(t *testing.T) { //nolint:paralleltest // serial: it says the process works for several fleets, and swaps the dry run, the package's own
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 4

[agents]
hub = { kind = "builder", repo = "me/acme" }
builder-1 = { kind = "builder", repo = "me/acme", reports_to = "hub" }
builder-2 = { kind = "builder", repo = "me/acme", reports_to = "hub" }
`)
	dryRun(t, false)
	ctx := environ.With(t.Context(), "", os.Environ()) // not a child's environment: the command's own, with newProject's fakes in it
	asked := context.WithValue(ctx, actingKey{}, &acting{agent: "builder-2", project: "acme"})
	t.Cleanup(environ.MustBeCarried())
	unknown := errNoCaller.Error()
	limit, other := map[string]string{argAgent: "builder-2", argPastLimit: "true"}, map[string]string{argAgent: "builder-1"}
	for _, c := range []struct {
		name, command string
		ctx           context.Context
		args          map[string]string
		want          string
	}{
		{"an agent's start of another", names.VerbStart, asked, other, "builder-2 may start only itself"},
		{"an agent's past-limit start", names.VerbStart, asked, limit, "--past-limit is a person's to give, and builder-2 is an agent"},
		{"an agent's past-limit up", names.VerbUp, asked, limit, "--past-limit is a person's to give, and builder-2 is an agent"},
		{"nobody's start", names.VerbStart, ctx, other, unknown},
		{"nobody's past-limit up", names.VerbUp, ctx, limit, unknown},
		{"nobody's park", names.VerbPark, ctx, other, unknown},
	} {
		out, code := capture(t, func() int { return commandRuns[c.command](c.ctx, p.file, c.args) })
		if code != ending.Code(ending.Refused) {
			t.Errorf("%s: exit %d, want refused\n%s", c.name, code, out)
		}
		says(t, c.name, out, c.want)
	}
	if n := p.starts(); len(n) != 0 {
		t.Errorf("it started %v", n)
	}
}

// Two Commands applied side by side in one process keep to their own: each
// applies only the plan its own caller was shown, says of itself alone that
// the fleet moved, and starts the instance its caller was told the name of.
//
// What it costs when this fails: one fleet's start is applied under the
// plan another fleet's caller was shown.
func TestCommandsSideBySideEachKeepToTheirOwn(t *testing.T) { //nolint:paralleltest // serial: it captures what the package's console prints
	keep := plan.Plan{Project: "acme", Actions: []plan.Action{{Agent: "builder-1", Do: plan.Start}}}
	shown := &acting{digest: keep.Digest(), args: map[string]string{"name": "builder-aaaa"}}
	other := &acting{digest: "another plan", args: map[string]string{"name": "builder-bbbb"}}
	applied := 0
	for _, a := range []*acting{shown, other} {
		ctx := context.WithValue(t.Context(), actingKey{}, a)
		capture(t, func() int {
			return handOrApply(ctx, nil, names.VerbStart, nil, keep, func() int { applied++; return 0 })
		})
		if got := runName(ctx, "builder"); got != a.args["name"] {
			t.Errorf("an instance is called %q, want %q", got, a.args["name"])
		}
	}
	if applied != 1 || shown.moved || !other.moved {
		t.Errorf("applied %d, moved %t and %t; want the plan shown applied alone, and the other told the fleet moved", applied, shown.moved, other.moved)
	}
}

// A note a Command left held is in the ledger as its own caller's, a person
// among them, whoever's session the process runs in.
//
// What it costs when this fails: the ledger says one fleet's agent sent a
// note another fleet's did.
func TestANoteLeftHeldIsItsOwnCallers(t *testing.T) {
	dryRun(t, false)
	d := ownDirs(t)
	t.Setenv("SKEIN_AGENT", "someone-else")
	for _, who := range []string{"hub", ""} {
		leftHeld(context.WithValue(t.Context(), actingKey{}, &acting{agent: who, project: "acme"}), d, "acme", "builder-1", "it is held down")
	}
	ls, _, err := ledger.Read(d, "acme")
	if err != nil || len(ls) != 2 || ls[0].By != "hub" || ls[1].By != roster.Operator {
		t.Errorf("the ledger's lines: %+v %v, want hub's and the operator's", ls, err)
	}
}

// What two Commands applied side by side say to their callers stays apart:
// each one's answer holds its own actions, its ledger lines among them, and
// a round beside them tells nobody.
//
// What it costs when this fails: a caller is told what another fleet's
// command did, and its own start reads as not made.
func TestCommandsSideBySideTellOnlyTheirOwnCaller(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entry
	was := commandRuns[names.VerbRelease]
	t.Cleanup(func() { commandRuns[names.VerbRelease] = was })
	both := make(chan struct{}, 2)
	log := func(ledger.Line) error { return nil }
	commandRuns[names.VerbRelease] = func(ctx context.Context, _ string, args map[string]string) int {
		both <- struct{}{}
		for len(both) < 2 { // each is under way before either tells
			runtime.Gosched()
		}
		for range 50 {
			_ = tee(ctx, log)(ledger.Line{Agent: args[argAgent], Action: ledger.Started})
			tell(ctx, spec.EngineActionDone, args[argAgent], "")
			_ = tee(t.Context(), log)(ledger.Line{Agent: "a-round's", Action: ledger.Started}) //nolint:contextcheck // a round's context, beside the Command's and not under it
		}
		return 0
	}
	got := map[string]*spec.EngineApplied{"hub": {}, "lead": {}}
	var wg sync.WaitGroup
	for who, out := range got {
		wg.Go(func() {
			*out = doCommand(t.Context(), "", spec.EngineCommand{Command: names.VerbRelease, Caller: who, Fleet: "acme", Args: map[string]string{argAgent: who}})
		})
	}
	wg.Wait()
	for who, out := range got {
		if len(out.Actions) != 100 {
			t.Errorf("%s is told %d actions, want its own 100", who, len(out.Actions))
		}
		for _, a := range out.Actions {
			if !strings.Contains(a.Action, who) {
				t.Fatalf("%s is told %+v", who, a)
			}
		}
	}
}

// A start team hands the worker is in the ledger as the agent's that ran
// team, though the act opens the fleet again for itself.
//
// What it costs when this fails: the ledger says the operator started an
// agent that another agent did, and nobody finds who changed the team.
func TestAStartTeamHandsOverIsItsCallers(t *testing.T) { //nolint:paralleltest // serial: engined swaps EngineDoor and con.DryRun()
	p, _ := engined(t, nil)
	shown := plan.Plan{Project: "acme", Actions: []plan.Action{{Agent: "builder", Do: lifeStart}}}
	var got spec.EngineApplied
	out, _ := capture(t, func() int {
		got = doCommand(t.Context(), p.file, spec.EngineCommand{
			Command: lifeStart, Caller: "hub", Fleet: "acme", Plan: shown.Digest(),
			Args: map[string]string{argAgent: "builder", "resume": "false"},
		})
		return got.Code
	})
	ls, _, err := ledger.Read(envDirs(t), "acme")
	if err != nil || got.Code != 0 || len(p.starts()) != 1 {
		t.Fatalf("start: %+v, starts %v, ledger %v\n%s", got, p.starts(), err, out)
	}
	n := 0
	for _, l := range ls {
		if l.Action != ledger.Started {
			continue
		}
		if n++; l.By != "hub" {
			t.Errorf("the start is by %q, want hub: %+v", l.By, l)
		}
	}
	if n != 1 {
		t.Errorf("the ledger holds %d starts, want 1: %+v", n, ls)
	}
}

// A fleet opened in a process of several, with no Command to name who asks,
// is nobody's: not the operator's, whose word passes every check.
//
// What it costs when this fails: work that lost its caller inside the Engine
// wakes any agent and is kept in the ledger as a person's.
func TestAFleetOpenedForNobodyIsNotAPersons(t *testing.T) { //nolint:paralleltest // serial: it says the process works for several fleets
	p := newProject(t, keepsRoster)
	t.Cleanup(environ.MustBeCarried())
	if fl, _ := openFleet(envDirs(t), p.file); fl != nil {
		t.Error("a fleet opened in no fleet's environment, in a process of several")
	}
	fl, code := openFleetIn(environ.With(t.Context(), "", os.Environ()), envDirs(t), p.file) // not a child's environment: the command's own, with newProject's fakes in it
	if fl == nil {
		t.Fatal(code)
	}
	if fl.By != callerUnread {
		t.Errorf("the fleet is opened for %q, want %q", fl.By, callerUnread)
	}
}
