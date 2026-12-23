package plan

import (
	"context"
	"strings"
	"testing"
	"time"

	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
)

// An engineer idle past its idle_timeout is not stood down while the lead
// it reports to is working, and is when the lead idles. Its ticket is not
// read: the stand-down is refused over unsaved work in its folder (R3).
//
// What it costs when this fails: an engineer waiting on its lead's answer is
// pushed through the repo's gates and its seat is thrown away, and the lead's
// next note wakes it for work the lead had the whole time.
func idleEngineer(t *testing.T, o func(*Observed), lead Observed) Action {
	t.Helper()
	hub := agent("hub", "lead", "", "", 0, 0)
	ld := agent("lead", "lead", "", "hub", 1, 0)
	b2 := agent("builder-2", "builder", "", "lead", 2, 0)
	b2.Effective.IdleTimeout = "10m"
	idle := Observed{Held: true, State: contract.Idle, Session: "s2", IdleSince: t0.Add(-12 * time.Minute)}
	if o != nil {
		o(&idle)
	}
	w := World{Project: "acme", Agents: []Agent{hub, ld, b2}, Observed: map[string]Observed{
		"hub": {Held: true, State: contract.Working, Session: "s0"}, "lead": lead, "builder-2": idle}}
	p := Make(context.Background(), w, guards(9), t0)
	for _, a := range p.Actions {
		if a.Agent == "builder-2" {
			return a
		}
	}
	t.Fatalf("no action for builder-2: %s", actions(p))
	return Action{}
}

func TestAnEngineerWhoseLeadIsWorkingIsNotStoodDown(t *testing.T) {
	t.Parallel()
	working := Observed{Held: true, State: contract.Working, Session: "s1"}
	idle := Observed{Held: true, State: contract.Idle, Session: "s1", IdleSince: t0.Add(-time.Minute)}

	act := idleEngineer(t, nil, working)
	if act.Do != Leave || !strings.Contains(act.Reason, "kept up: lead, which it reports to, is working") {
		t.Errorf("lead working: %s %q", act.Do, act.Reason)
	}
	if act := idleEngineer(t, nil, idle); act.Do != Sleep {
		t.Errorf("lead idle: %s %q", act.Do, act.Reason)
	}
}

// A seat at its prompt while its own skein job holds or waits for a slot is not idle: it
// is neither stood down past its idle_timeout nor paused for a start that waits, and its
// idle clock starts as its last job lets the slot go.
//
// What it costs when this fails: a seat that ended its turn to wait for its gate is told
// to stand down, and its place in the slot's queue, or the run itself, is thrown away.
func TestASeatWaitingOnItsOwnJobIsNotIdle(t *testing.T) {
	t.Parallel()
	lead := Observed{Held: true, State: contract.Idle, Session: "s1", IdleSince: t0.Add(-time.Minute)}
	const job = "it holds or waits for a skein job's slot"
	if act := idleEngineer(t, func(o *Observed) { o.Job = job }, lead); act.Do != Leave || !strings.Contains(act.Reason, "kept up: "+job) {
		t.Errorf("its job in the queue: %s %q", act.Do, act.Reason)
	}
	if act := idleEngineer(t, func(o *Observed) { o.JobEnded = t0.Add(-9 * time.Minute) }, lead); act.Do != Leave {
		t.Errorf("its job ended 9m ago, under its idle_timeout of 10m: %s %q", act.Do, act.Reason)
	}
	if act := idleEngineer(t, func(o *Observed) { o.JobEnded = t0.Add(-11 * time.Minute) }, lead); act.Do != Sleep || !strings.Contains(act.Reason, "idle 11m0s") {
		t.Errorf("its job ended 11m ago: %s %q", act.Do, act.Reason)
	}
	if act := idleEngineer(t, func(o *Observed) { o.JobEnded = t0.Add(-time.Hour) }, lead); act.Do != Sleep || !strings.Contains(act.Reason, "idle 12m0s") {
		t.Errorf("a job before its last turn: %s %q", act.Do, act.Reason)
	}

	hub, b1, b2 := agent("hub", "lead", "", "", 0, 0), agent("builder-1", "builder", "", "hub", 1, 0), agent("builder-2", "builder", "", "hub", 2, 0)
	for name, c := range map[string]struct {
		job  string
		want string
	}{"with a job": {job, Leave}, "with none": {"", Park}} {
		o := Observed{Held: true, State: contract.Idle, Session: "s2", IdleSince: t0.Add(-time.Hour), Job: c.job}
		p := Make(context.Background(), World{Project: "acme", Agents: []Agent{hub, b1, b2},
			Observed: map[string]Observed{"hub": lead, "builder-1": o}, Fleet: guardcontract.Fleet{Running: 2, Machine: 2}}, guards(2), t0)
		for _, act := range p.Actions {
			if act.Agent == "builder-1" && act.Do != c.want {
				t.Errorf("%s, as builder-2 waits on the cap: %s %q, want %s", name, act.Do, act.Reason, c.want)
			}
		}
	}
}
