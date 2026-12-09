package loop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// liveLog is a log whose agents last ran an hour before at, and whose only
// open ticket is acme#7, builder-1's.
type liveLog struct {
	Log
	at time.Time
}

func (l liveLog) Runs(string) plan.Runs { return plan.Runs{Last: l.at.Add(-time.Hour)} }
func (l liveLog) Tickets() Tickets {
	return func(_ context.Context, agents []string) map[string]Ticket {
		for _, a := range agents {
			if a == "builder-1" {
				return map[string]Ticket{a: {Open: "acme#7"}}
			}
		}
		return nil
	}
}

type liveHost struct {
	Host
	log liveLog
	err error
}

func (h liveHost) Log() (Log, error) { return h.log, h.err }

// liveStand is a Stand whose builder-2 folder holds a commit no remote does,
// and whose builder-3 folder could not be read.
type liveStand struct{ Stand }

func (liveStand) Dir(a plan.Agent) string { return "/agents/" + a.Name }
func (liveStand) Unsaved(_ context.Context, dir string, _ bool) (string, spec.Settled) {
	one := 1
	switch dir {
	case "/agents/builder-2":
		return "1 commit not pushed", spec.Settled{Unpushed: &one}
	case "/agents/builder-3":
		return "git status could not be read", spec.Settled{}
	}
	zero := 0
	return "", spec.Settled{Dirty: &zero, Unpushed: &zero}
}

// The live work of a down on-demand agent: its open ticket, by the forge's
// state, or a commit its folder holds unpushed. A folder that could not be
// read is no live work, an agent running or held down by a person is not
// read, and an unread log or a restart turned off reads nothing.
//
// What it costs when this fails: an agent that crashed mid-ticket stays
// down until a person looks, or one a person parked starts again.
func TestTheLiveWorkOfADownAgentIsItsOpenTicketOrUnsavedWork(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_800_000_000, 0)
	od := func(name string) plan.Agent { return plan.Agent{Name: name, OnDemand: true} }
	parked := od("parked")
	parked.Parked = true
	agents := []plan.Agent{od("builder-1"), od("builder-2"), od("builder-3"), od("clean"), od("running"), od("asked"), parked}
	world := func() plan.World {
		return plan.World{Sweep: plan.Sweep{Restart: true}, Observed: map[string]plan.Observed{
			"running": {Held: true}, "asked": {Ended: plan.EndedAsked},
		}}
	}
	c := &Crew{Agents: agents, Stand: liveStand{}}
	w := world()
	c.observeLive(t.Context(), &w, liveHost{log: liveLog{at: at}})
	want := map[string]string{"builder-1": "its ticket acme#7 is open", "builder-2": "1 commit not pushed"}
	for _, a := range agents {
		if got := w.Observed[a.Name].Live; got != want[a.Name] {
			t.Errorf("%s: live %q, want %q", a.Name, got, want[a.Name])
		}
	}
	if w.Observed["builder-1"].RanAt != at.Add(-time.Hour) {
		t.Errorf("its last start was not read: %v", w.Observed["builder-1"].RanAt)
	}
	for name, h := range map[string]liveHost{"an unread log": {err: errors.New("unread")}, "restart off": {log: liveLog{at: at}}} {
		w := world()
		w.Sweep.Restart = name != "restart off"
		c.observeLive(t.Context(), &w, h)
		for n, o := range w.Observed {
			if o.Live != "" {
				t.Errorf("%s: %s has live work %q", name, n, o.Live)
			}
		}
	}
}
