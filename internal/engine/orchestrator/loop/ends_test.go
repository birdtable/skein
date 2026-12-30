package loop

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// past is a log with one run that was asked to stand down.
type past struct{ asked }

func (past) QueuedSince() map[string]time.Time { return nil }
func (past) Ending(agent string) (bool, bool)  { return agent == "hub", false }
func (past) Runs(string) plan.Runs             { return plan.Runs{} }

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
	(&Crew{}).observeEnds(&w, host{})
	if w.Observed["hub"].Ended != plan.EndedAsked || w.Observed["builder"].Ended != plan.EndedOwn || !w.Observed["builder"].Cleared || w.Context == nil {
		t.Errorf("read: %+v", w.Observed)
	}
	w = world()
	(&Crew{}).observeEnds(&w, host{err: errors.New("unread")})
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
	if p.Unread != "" || len(p.Actions) != 1 || p.Actions[0].Do != plan.Refused || p.Actions[0].Reason != "the history is unread: skein-engine is not up" {
		t.Errorf("unread %q, actions %+v; want the one start refused with why", p.Unread, p.Actions)
	}
}

// rebooted is a host whose hub was last started before the machine's boot.
type rebooted struct {
	Host
	ran, boot time.Time
}

func (r rebooted) Log() (Log, error)            { return ranAt{at: r.ran}, nil }
func (r rebooted) Boot() (*time.Time, []string) { return &r.boot, nil }

type ranAt struct {
	past
	at time.Time
}

func (r ranAt) Runs(string) plan.Runs { return plan.Runs{Last: r.at} }

// kindAsks is an event source that keeps the kinds it was asked for, "" for
// a read of every kind, and holds ends.
type kindAsks struct {
	asked *[]string
	ends  []spec.SpoolEvent
}

func (k kindAsks) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return k.OfKind(project, "", from, to)
}

func (k kindAsks) OfKind(_, kind string, _, _ time.Time) (spec.SpoolRead, error) {
	*k.asked = append(*k.asked, kind)
	return spec.SpoolRead{Events: k.ends}, nil
}

// Whether a run from before the boot was seen to end is read from the
// session ends alone, and once it is known it is asked no more, by the next
// round, by one after the Engine starts again or by a send: an end at once,
// and none at all once a look some minutes after the first finds none either.
// A new run of the agent is looked for again, and a command keeps nothing.
//
// What it costs when this fails: with one agent down since before a reboot,
// each round and each send reads every event the fleet has had since.
func TestACrashIsReadFromTheSessionEndsUntilItIsKnown(t *testing.T) { //nolint:paralleltest // serial: it swaps the build's event source
	var asked []string
	now := time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC)
	ran := now.AddDate(0, 0, -14)
	src := kindAsks{asked: &asked, ends: []spec.SpoolEvent{{Agent: "hub", Kind: spec.SpoolSessionEnd, TS: ran.Add(time.Minute)}}}
	t.Cleanup(spec.RegisterEvents(func(string) spec.EventSource { return src }))
	d := paths.Dirs{Cache: isolate.TempDir(t)}
	look := func(watching bool, at, ran time.Time) {
		asked = nil
		w := plan.World{Observed: map[string]plan.Observed{"hub": {Dead: true}, "builder": {Dead: true}}}
		// a crew of its own each time, as after a restart
		c := &Crew{Roster: &roster.Formation{Project: "acme"}, Dirs: d, Watching: watching, Now: func() time.Time { return at }}
		c.keepEnds(c.observeCrash(&w, rebooted{ran: ran, boot: now.Add(-time.Hour)}))
		if hub, builder := w.Observed["hub"].EndSeen, w.Observed["builder"].EndSeen; hub != spec.Yes || builder != spec.No {
			t.Errorf("at %s: the hub's end reads %v and the builder's %v, want seen and not", at, hub, builder)
		}
	}
	for _, c := range []struct {
		name     string
		watching bool
		at       time.Time
		asks     int
	}{
		{"a send, which keeps nothing", false, now, 1},
		{"the first round", true, now, 1},
		{"a round soon after", true, now.Add(time.Minute), 1},
		{"a round past the time an end may still come", true, now.Add(11 * time.Minute), 1},
		{"the next round", true, now.Add(12 * time.Minute), 0},
		{"a send after it", false, now.Add(13 * time.Minute), 0},
	} {
		look(c.watching, c.at, ran)
		if len(asked) != c.asks || c.asks > 0 && asked[0] != spec.SpoolSessionEnd {
			t.Errorf("%s asked for the kinds %q, want %d of %q: \"\" is every kind", c.name, asked, c.asks, spec.SpoolSessionEnd)
		}
	}
	src.ends[0].TS = ran.Add(2 * time.Hour)
	if look(true, now.Add(14*time.Minute), ran.Add(time.Hour)); len(asked) != 1 {
		t.Errorf("a later run was looked for %d times, want once", len(asked))
	}
}
