package loop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/plan"
)

// past is a log with one run that was asked to stand down.
type past struct{ asked }

func (past) QueuedSince() map[string]time.Time { return nil }
func (past) Ending(agent string) (bool, bool)  { return agent == "hub", false }
func (past) LastRan(string) time.Time          { return time.Time{} }
func (past) Tickets() Tickets {
	return func(context.Context, []string) map[string]Ticket { return nil }
}

// host is the Host these rules ask; anything else it is asked panics.
type host struct {
	Host
	err    error
	unread []string
}

func (h host) Log() (Log, error)              { return past{}, h.err }
func (host) Cleared(agent string) bool        { return agent == "builder" }
func (host) LastContext(string) (int64, bool) { return 0, false }
func (h host) Boot() (*time.Time, []string)   { return nil, h.unread }

// What it costs when this fails: an agent asked to stand down is resumed as
// if it had crashed, or an unread log is read as an ending.
func TestHowARunEndedIsReadFromTheLogOrNotAtAll(t *testing.T) {
	t.Parallel()
	zero := 0
	world := func() plan.World {
		return plan.World{Observed: map[string]plan.Observed{"hub": {}, "builder": {Dead: true, Exit: &zero}}}
	}
	w := world()
	(&Crew{}).observeEnds(t.Context(), &w, host{})
	if w.Observed["hub"].Ended != plan.EndedAsked || w.Observed["builder"].Ended != plan.EndedOwn || !w.Observed["builder"].Cleared || w.Context == nil {
		t.Errorf("read: %+v", w.Observed)
	}
	w = world()
	(&Crew{}).observeEnds(t.Context(), &w, host{err: errors.New("unread")})
	if w.Observed["hub"].Ended != "" || w.Observed["builder"].Ended != "" {
		t.Errorf("an unread log said how a run ended: %+v", w.Observed)
	}
}

// What it costs when this fails: a machine whose boot time is unknown has its
// exits read as crashes, or the plan never says why it could not tell.
func TestAnUnreadBootTimeIsSaid(t *testing.T) {
	t.Parallel()
	w := plan.World{Observed: map[string]plan.Observed{"hub": {Dead: true}}}
	(&Crew{}).observeCrash(&w, host{unread: []string{"boot time: no such file"}})
	if w.BootUnread != "boot time: no such file" || !w.Boot.IsZero() {
		t.Errorf("boot %v, unread %q", w.Boot, w.BootUnread)
	}
}

// A round that cannot read the ledger refuses every start and says why.
//
// What it costs when this fails: an agent a person stopped is started again,
// or a queued start goes ahead with none of what it was asked with.
func TestARoundWithAnUnreadLedgerStartsNothing(t *testing.T) {
	t.Parallel()
	c := &Crew{Agents: []plan.Agent{{Name: "builder"}}}
	w := plan.World{Project: "acme", Observed: map[string]plan.Observed{}}
	c.markFromLog(&w, host{err: errors.New("skein-engine is not up")})
	w.Agents = c.Agents
	p := plan.Make(t.Context(), w, nil, time.Time{})
	if p.Unread != "" || len(p.Actions) != 1 || p.Actions[0].Do != plan.Refused || p.Actions[0].Reason != "the ledger is unread: skein-engine is not up" {
		t.Errorf("unread %q, actions %+v; want the one start refused with why", p.Unread, p.Actions)
	}
}
