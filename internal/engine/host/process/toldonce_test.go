package process

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	noticefake "github.com/birdtable/skein/internal/adapters/notice/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// tellDB is a fleet's database that says who runs and keeps notices.
type tellDB struct {
	*needDB
	*noticefake.Notices
}

// toldBox is an inbox that keeps each note put into it, by agent.
type toldBox map[string][]spec.InboxNote

func (b toldBox) Post(_ context.Context, _, _, agent string, n spec.InboxNote) error {
	b[agent] = append(b[agent], n)
	return nil
}

func (b toldBox) Pending(string, string, string) (int, error) { return 0, nil }

// heldLines are held lines, each told once Told says so.
type heldLines struct {
	lines []spec.HeldLine
	told  map[string]bool
}

func (h *heldLines) Overdue(time.Time) ([]spec.HeldLine, error) {
	return slices.DeleteFunc(slices.Clone(h.lines), func(l spec.HeldLine) bool { return h.told[l.ID] }), nil
}

func (h *heldLines) Told(l spec.HeldLine) error { h.told[l.ID] = true; return nil }

// telling is acme, a fleet a Command gave a worker and nobody handed over,
// with hub's session alive (pid 11), and lead's and builder's ended (12).
type telling struct {
	db    tellDB
	box   toldBox
	lines *heldLines
	fl    *Fleets
	now   time.Time
	leads []string
}

func newTelling() *telling {
	pid := func(n int) *int { return &n }
	p := &telling{box: toldBox{}, lines: &heldLines{told: map[string]bool{}}, now: time.Date(2026, 12, 22, 17, 49, 0, 0, time.UTC), leads: []string{"hub", "lead"}}
	p.db = tellDB{needDB: &needDB{bindings: []spec.Binding{
		{Project: "acme", Agent: "hub", PID: pid(11), At: p.now.Add(-time.Hour)},
		{Project: "acme", Agent: "lead", PID: pid(12), At: p.now.Add(-time.Hour)},
		{Project: "acme", Agent: "builder", PID: pid(12), At: p.now.Add(-time.Hour)},
	}}, Notices: noticefake.New()}
	p.fl = NewFleets(func() time.Time { return p.now })
	p.fl.host = "box"
	p.fl.dbs["acme"] = p.db
	p.fl.reached["acme"] = spec.Fleet{Name: "acme", File: "/w/acme/skein.toml"}
	return p
}

// engine is the teller of an engine just started over the same rows.
func (p *telling) engine(t *testing.T) *teller {
	t.Helper()
	return newTeller(p.fl, Config{Machine: "box", State: "/state", Say: t.Logf,
		Inbox: func(spec.InboxRows) spec.Inbox { return p.box },
		Alive: func(pid int, _ string) spec.Tri { return map[int]spec.Tri{11: spec.Yes, 12: spec.No}[pid] },
		Leads: func(string) ([]string, error) { return p.leads, nil }, Lines: p.lines}, func() time.Time { return p.now })
}

// rounds runs e's rounds for d, one a minute.
func (p *telling) rounds(t *testing.T, e *teller, d time.Duration) {
	t.Helper()
	for range d / time.Minute {
		e.round(t.Context())
		p.now = p.now.Add(time.Minute)
	}
}

// A fleet that has a worker for its Commands and was never handed over is
// told to its leads once, after 3 minutes, with the line that hands it
// over, and not again by an engine started later. A lead whose session
// ended is left no note, which would start it, and is told once it runs.
//
// What it costs when this fails: nothing restarts a fleet's agents and
// nobody knows (B-727); or its lead is told every minute; or a notice
// starts a parked agent of a fleet nobody handed over (R1).
func TestALeadThatRunsIsToldOnceThatItsFleetIsNotKept(t *testing.T) {
	t.Parallel()
	p := newTelling()
	e := p.engine(t)
	p.rounds(t, e, 3*time.Minute)
	if len(p.box) != 0 {
		t.Fatalf("told before 3 minutes had passed: %v", p.box)
	}
	p.rounds(t, e, 5*time.Minute)
	p.rounds(t, p.engine(t), 10*time.Minute)
	if n := p.box["hub"]; len(n) != 1 || !strings.Contains(n[0].Text, "isn't looking after acme") || !strings.Contains(n[0].Text, "fleet start") {
		t.Fatalf("hub is told %+v, want once, with the line that hands the fleet over", n)
	}
	if n := p.box["lead"]; len(n) != 0 {
		t.Fatalf("a lead whose session ended is left %+v, want nothing", n)
	}
	eleven := 11
	p.db.bindings[1].PID = &eleven // lead's session runs
	p.rounds(t, p.engine(t), 10*time.Minute)
	if len(p.box["lead"]) != 1 || len(p.box["hub"]) != 1 {
		t.Errorf("once lead runs: %d notes to lead and %d to hub, want one each", len(p.box["lead"]), len(p.box["hub"]))
	}
}

// A lead parked or stopped since its session was bound is left no note,
// though a process holds its pid, nor is one whose process is unread or
// unnamed; the same goes for the writer of a held line, which stays to be
// told.
//
// What it costs when this fails: a park or a stop is undone by a notice (R1).
func TestAnAgentThatDoesNotRunIsLeftNoNote(t *testing.T) {
	t.Parallel()
	unread := 13
	for name, set := range map[string]func(p *telling){
		"parked":  func(p *telling) { p.db.agents = hubIs(spec.AgentParked, p.now) },
		"stopped": func(p *telling) { p.db.agents = hubIs(spec.AgentStopped, p.now) },
		"unread":  func(p *telling) { p.db.bindings[0].PID = &unread },
		"unnamed": func(p *telling) { p.db.bindings[0].PID = nil },
	} {
		p := newTelling()
		p.lines.lines = []spec.HeldLine{{Project: "acme", ID: "a1", Who: "hub", Text: "NOW (hub): 17:45Z one", Why: "no worker", Since: p.now}}
		set(p)
		p.rounds(t, p.engine(t), 10*time.Minute)
		if len(p.box) != 0 || p.lines.told["a1"] {
			t.Errorf("hub %s: left %v, its line marked told %v", name, p.box, p.lines.told["a1"])
		}
	}
}

// hubIs is hub's row on this machine, in state since at.
func hubIs(state string, at time.Time) []spec.AgentState {
	return []spec.AgentState{{Project: "acme", Agent: "hub", Machine: "box", State: state, Since: at}}
}

// A fleet on the list that can't be owned gives its leads the reason, the
// answer of the engine's fleets carries it, and owning the fleet ends both.
//
// What it costs when this fails: a fleet lost at a restart is told as one
// never handed over, and the person hands it over again to no effect.
func TestAFleetThatCantBeOwnedSaysWhy(t *testing.T) {
	t.Parallel()
	p := newTelling()
	p.fl.reached = map[string]spec.Fleet{}
	file := roster(t, "acme")
	p.fl.open = func(string) (FleetDatabase, error) { return nil, errors.New("the disk is away") }
	delete(p.fl.dbs, "acme")
	p.fl.restore([]spec.Fleet{{Name: "acme", File: file}}, t.Logf)
	if why := p.fl.Refused()["acme"]; !strings.Contains(why, "the disk is away") {
		t.Fatalf("the refusal reads %q", why)
	}
	p.fl.dbs["acme"] = p.db // open for the hooks since
	p.rounds(t, p.engine(t), 5*time.Minute)
	if n := p.box["hub"]; len(n) != 1 || !strings.Contains(n[0].Text, "can't look after acme") || !strings.Contains(n[0].Text, "the disk is away") {
		t.Errorf("hub is told %+v, want once, with the reason", n)
	}
	p.fl.restore([]spec.Fleet{{Name: "acme", File: file}}, t.Logf)
	if len(p.fl.Refused()) != 0 || len(p.fl.unkept()) != 0 {
		t.Errorf("an owned fleet is still refused: %v, %v", p.fl.Refused(), p.fl.unkept())
	}
}

// A run-log line held too long is told once to its writer, with why, where
// its session runs; one whose writer ended is not marked told, and is told
// when it runs again. Neither note counts as one an agent or a person sent,
// which is what wakes an agent.
//
// What it costs when this fails: a seat reads "held" and never learns its
// line is not on the log (B-727), or a finished agent is woken to hear it.
func TestAHeldLineIsToldToItsWriterOnce(t *testing.T) {
	t.Parallel()
	p := newTelling()
	p.leads = nil
	since := p.now.Add(-4 * time.Minute)
	p.lines.lines = []spec.HeldLine{
		{Project: "acme", ID: "a1", Who: "hub", Text: "NOW (hub): 17:45Z one", Why: "no worker", Since: since},
		{Project: "acme", ID: "b2", Who: "builder", Text: "NOW (builder): 17:45Z two", Why: "no worker", Since: since},
	}
	p.rounds(t, p.engine(t), 5*time.Minute)
	n := p.box["hub"]
	if len(n) != 1 || !strings.Contains(n[0].Text, "17:45Z") || !strings.Contains(n[0].Text, "no worker") {
		t.Fatalf("hub is told %+v, want once, since when and why", n)
	}
	if strings.HasPrefix(n[0].ID, "send-") || strings.HasPrefix(n[0].ID, "msg-") {
		t.Errorf("the note's id %q is a sent message's, which wakes its agent", n[0].ID)
	}
	if len(p.box["builder"]) != 0 || p.lines.told["b2"] {
		t.Errorf("a writer whose session ended: left %v, marked told %v", p.box["builder"], p.lines.told["b2"])
	}
}

// With no database open, as with no session that calls, nothing is opened
// to tell anyone, and nobody counts as told.
//
// What it costs when this fails: an idle fleet's database is opened every
// minute, or its leads are never told once they are back.
func TestNothingIsOpenedToTell(t *testing.T) {
	t.Parallel()
	p := newTelling()
	p.fl.open = func(string) (FleetDatabase, error) {
		t.Error("a database was opened")
		return nil, errors.New("closed")
	}
	p.fl.has = func(string) (bool, error) { return true, nil }
	delete(p.fl.dbs, "acme")
	e := p.engine(t)
	p.rounds(t, e, 5*time.Minute)
	p.fl.dbs["acme"] = p.db
	p.rounds(t, e, 2*time.Minute)
	if len(p.box["hub"]) != 1 {
		t.Errorf("once its database is open hub is told %d times, want once", len(p.box["hub"]))
	}
}
