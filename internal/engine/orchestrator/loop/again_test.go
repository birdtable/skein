package loop

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
	"github.com/birdtable/skein/internal/plan"
)

// keeps is a stand whose holds and stand-down requests are kept, for the
// park's and the ask's whole path.
type keeps struct {
	stand
}

func (*keeps) Holds() plan.Holds                                                 { return plan.HoldsIn(&holdfake.Holds{}, "acme") }
func (*keeps) Dir(a plan.Agent) string                                           { return "/agents/" + a.Name }
func (*keeps) Session(context.Context, plan.Agent, plan.Observed, string) string { return "s-1" }
func (s *keeps) Gone(string)                                                     { s.done = append(s.done, "gone") }
func (s *keeps) Ask(_ context.Context, _, session, by string) (Request, error) {
	s.done = append(s.done, "ask")
	return Request{Session: session, By: by}, nil
}

// A round parks or stands down an agent on what it read at its start, and
// that reading may be wrong by the time it acts: an agent read idle took a
// turn since, one read dead was resumed. Each acts only where its one agent
// read again just before still bears it out; otherwise nothing is
// closed or asked, and the outcome says why.
//
// What it costs when this fails: a round closes or asks a session mid turn
// on a stale reading, the kill R3 forbids.
func TestARoundActsOnlyOnABeliefItReadsAgain(t *testing.T) {
	t.Parallel()
	idle := plan.Observed{State: contract.Idle}
	dead := plan.Observed{Dead: true}
	working := Fresh{Live: true, State: contract.Working}
	atPrompt := Fresh{Live: true, State: contract.Idle}
	for _, c := range []struct {
		name  string
		do    string // park or sleep
		a     plan.Agent
		o     plan.Observed
		again Fresh
		acts  bool
	}{
		{"park, read idle, working now", "park", plan.Agent{Name: "builder"}, idle, working, false},
		{"park, read idle, gone now", "park", plan.Agent{Name: "builder"}, idle, Fresh{}, false},
		{"park, read idle, unread now", "park", plan.Agent{Name: "builder"}, idle, Fresh{Unread: "no config home"}, false},
		{"park, read idle, idle now", "park", plan.Agent{Name: "builder"}, idle, atPrompt, true},
		{"ask, read idle, working now", "sleep", plan.Agent{Name: "builder"}, idle, working, false},
		{"ask, read idle, unread now", "sleep", plan.Agent{Name: "builder"}, idle, Fresh{Unread: "no config home"}, false},
		{"ask, read idle, idle now", "sleep", plan.Agent{Name: "builder"}, idle, atPrompt, true},
		{"close asked, read idle, working now", "sleep", plan.Agent{Name: "builder", Asleep: true}, idle, working, false},
		{"close stopped, read idle, working now", "sleep", plan.Agent{Name: "builder", Stopped: "stop"}, idle, working, false},
		{"close dead, read dead, running now", "sleep", plan.Agent{Name: "builder"}, dead, atPrompt, false},
		{"close dead, read dead, unread now", "sleep", plan.Agent{Name: "builder"}, dead, Fresh{Unread: "no config home"}, false},
		{"close dead, read dead, gone now", "sleep", plan.Agent{Name: "builder"}, dead, Fresh{}, true},
	} {
		s, l := &keeps{}, &closes{}
		fl := &Crew{Stand: s, Launcher: l, Now: func() time.Time { return time.Unix(100, 0) },
			Again: func(context.Context, plan.Agent, plan.Observed) Fresh { return c.again }}
		act := plan.Action{Agent: "builder", Reason: "idle 30m"}
		var out string
		var err error
		if c.do == "park" {
			out, err = fl.Park(t.Context(), c.a, act, c.o)
		} else {
			out, err = fl.Sleep(t.Context(), c.a, act, c.o)
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		left := strings.HasPrefix(out, LeftAsItWas)
		if left == c.acts || (left && (l.n != 0 || len(s.done) != 0)) || (c.acts && l.n+len(s.done) == 0) {
			t.Errorf("%s: %q, %d closes, did %q", c.name, out, l.n, s.done)
		}
	}
}
