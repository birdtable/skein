package loop

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/plan"
)

type asked map[string]string

func (a asked) Closed(agent string) bool    { return a[agent] == "closed" }
func (a asked) Fresh(agent string) bool     { return a[agent] == "fresh" }
func (a asked) Account(agent string) string { return a[agent+" account"] }

// What it costs when this fails: a queued start forgets what it was asked
// for, or a closed session is closed again.
func TestTheMarksPutWhatWasAskedOnEachAgent(t *testing.T) {
	t.Parallel()
	log := asked{"hub": "closed", "builder": "fresh", "builder account": "spare"}
	agents := []plan.Agent{{Name: "hub"}, {Name: "builder"}}
	w := plan.World{Observed: map[string]plan.Observed{"hub": {Dead: true}, "builder": {Dead: true}}}
	MarkClosed(&w, log)
	MarkFresh(agents, log)
	MarkQueuedAccount(agents, log)
	if !w.Observed["hub"].Closed || w.Observed["builder"].Closed {
		t.Errorf("closed: %+v", w.Observed)
	}
	if agents[0].Fresh || !agents[1].Fresh || agents[0].Account != "" || agents[1].Account != "spare" {
		t.Errorf("agents: %+v", agents)
	}
}

// What it costs when this fails: an agent that works is read as settled and
// stopped, or one that refused is asked again and again.
func TestAStandDownIsSettledOnlyIdleAndDelivered(t *testing.T) {
	t.Parallel()
	delivered := func() bool { return true }
	idle := plan.Observed{Held: true, State: contract.Idle, IdleSince: time.Unix(100, 0)}
	o := idle
	(&Crew{}).StandingDown(&o, StandDown{Delivered: delivered, RefusedAt: time.Unix(50, 0)})
	if !o.Settled || !o.Refusal || o.StoodDownRefused {
		t.Errorf("refused before it went idle: %+v", o)
	}
	o = idle
	o.State = contract.Working
	(&Crew{}).StandingDown(&o, StandDown{Delivered: delivered})
	if o.Settled || o.Refusal {
		t.Errorf("busy: %+v", o)
	}
}

// linked is a Log that says each agent's runs; nothing else of it is read.
type linked struct {
	Log
	runs map[string]plan.Runs
}

func (l linked) Runs(agent string) plan.Runs { return l.runs[agent] }

// What it costs when this fails: a switch is relinked every round, or plan
// says nothing of an agent no link was seen for.
func TestTheMarksPutEachRunsRemoteLinkOnItsSession(t *testing.T) {
	t.Parallel()
	w := plan.World{Observed: map[string]plan.Observed{"hub": {Held: true}, "builder": {Held: true}}}
	MarkRelinked(&w, linked{runs: map[string]plan.Runs{"hub": {RanOn: "first", Relinked: "second"},
		"builder": {RanOn: "first", UnlinkedOn: "second", Unlinks: 2, UnlinkWhy: "why"}}})
	if o := w.Observed["hub"]; o.RanOn != "first" || o.Relinked != "second" || o.Unlinks != 0 {
		t.Errorf("hub: %+v", o)
	}
	if o := w.Observed["builder"]; o.RanOn != "first" || o.Relinked != "" || o.UnlinkedOn != "second" || o.Unlinks != 2 || o.UnlinkWhy != "why" {
		t.Errorf("builder: %+v", o)
	}
}
