package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// twoRunning is two agents at their prompts, each held by the launcher, and
// the fleet as a whole read had it.
func twoRunning(t *testing.T) *crew {
	t.Helper()
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 5

[agents]
hub  = { kind = "lead", repo = "me/acme" }
solo = { kind = "builder", repo = "me/acme" }
`)
	for _, name := range []string{"hub", "solo"} {
		p.worktree(t, name)
		p.fake.Hold("acme", name)
	}
	p.session(t, map[string]string{"hub": "idle", "solo": "idle"})
	return wholeRead(t, p)
}

// A command's line that no round reads, written while a round of one agent
// waits for its turn, moves nothing: the round keeps the plan it made.
//
// What it costs when this fails: a round for one agent's event reads every
// agent as outside skein's launcher.
func TestALineNoRoundReadsLeavesAnEventsRoundAsItWas(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	was := twoRunning(t)
	turn := func() func() {
		if err := ledger.Append(envDirs(t), ledger.Line{At: time.Now(), Project: "acme", Action: spec.LedgerJobTaken, Reason: "check"}); err != nil {
			t.Error(err)
		}
		return func() {}
	}
	fl, made, release, ok := planAgents(t.Context(), was, []string{"hub"}, turn)
	if !ok {
		t.Fatal("the round read the whole fleet")
	}
	defer release()
	for _, name := range []string{"hub", "solo"} {
		if !fl.World.Observed[name].Held {
			t.Errorf("%s is not held: %+v", name, fl.World.Observed[name])
		}
	}
	for _, a := range made.Actions {
		if strings.Contains(a.Reason, "outside skein's launcher") {
			t.Errorf("%s: %s", a.Agent, a.Reason)
		}
	}
}

// listsAll is a round's Host whose list names every agent, whichever were
// asked for.
type listsAll struct {
	reading
	all reading
}

func (h listsAll) Listing(ctx context.Context, observed map[string]plan.Observed, listErr error) loop.Listing {
	return h.all.Listing(ctx, observed, listErr)
}

// A read of one agent leaves the others as they were, though the runtime's
// list names them too; a read of no agent is refused.
//
// What it costs when this fails: an agent nobody asked the launcher of loses
// its session, and is read as outside skein's launcher.
func TestAReadOfSomeAgentsLeavesTheOthersHeld(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	was := twoRunning(t)
	next := reread(t.Context(), was)
	next.takeLedger()
	wide := next.reading()
	wide.was = was.report
	narrow := wide
	narrow.of = []string{"hub"}
	next.budgets, next.of = was.budgets, narrow.of
	if !next.ReadAgents(t.Context(), listsAll{narrow, wide}, &was.Crew, narrow.of) {
		t.Fatal("hub was not read alone")
	}
	if o := next.World.Observed["solo"]; !o.Held {
		t.Errorf("solo, which was not read, is not held: %+v", o)
	}
	none := reread(t.Context(), was)
	none.takeLedger()
	if none.readAgents(t.Context(), was, nil, nil) {
		t.Error("a read of no agent stood in for one of the whole fleet")
	}
}
