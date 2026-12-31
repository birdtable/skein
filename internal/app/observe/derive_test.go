package observe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func dead(int, string) spec.Tri { return spec.No }
func runs(int, string) spec.Tri { return spec.Yes }

// Each Drift field turns its own branch on and no other: the same facts,
// with and without it, give status's answer and the view's, and with every field off the shared tree decides.
//
// What it costs when this fails: deciding one question moves another
// surface's answer with it, unseen.
func TestEachDriftFieldTurnsOnlyItsBranch(t *testing.T) {
	pid := 4101
	bound := &state.Binding{SessionID: "0b6e9c1f-aaaa", PID: &pid}
	record := spec.SessionRead{Record: spec.Session{PID: 4101, Status: spec.StatusIdle}}
	for _, c := range []struct {
		name     string
		a        observed.Agent
		p        observed.Project
		alive    spec.Liveness
		d        observed.Drift
		state    contract.State
		why      string
		answered func(observed.Answer) bool
	}{
		{"bound, may run", observed.Agent{Binding: bound, LedgerRead: true, Ran: spec.No}, observed.Project{}, runs, observed.Drift{}, contract.Unknown, "bound session 0b6e9c1f may still run as pid 4101", func(a observed.Answer) bool { return a.BoundRuns }},
		{"bound, dead", observed.Agent{Binding: bound, LedgerRead: true, Ran: spec.No}, observed.Project{}, dead, observed.Drift{}, contract.Unknown, "no live session, and the fleet's history holds no start of it", func(a observed.Answer) bool { return a.Gone }},
		{"a record unread", observed.Agent{}, observed.Project{Unreadable: 1}, nil, observed.Drift{}, contract.Unknown, "1 session record here", nil},
		{"ledger ended", observed.Agent{Records: []spec.SessionRead{record}, Alive: spec.No, LedgerRead: true, Ran: spec.Yes, Clean: spec.Yes}, observed.Project{}, nil, observed.Drift{}, contract.Exited, "", func(a observed.Answer) bool { return !a.Unended }},
		{"ledger unended", observed.Agent{Records: []spec.SessionRead{record}, Alive: spec.No, LedgerRead: true, Ran: spec.Yes, Clean: spec.No}, observed.Project{}, nil, observed.Drift{}, contract.StoppedUnexpectedly, "", func(a observed.Answer) bool { return a.Unended }},
		{"ledger silent", observed.Agent{Records: []spec.SessionRead{record}, Alive: spec.No, LedgerRead: true, Ran: spec.No}, observed.Project{}, nil, observed.Drift{}, contract.Unknown, "its last session has ended", func(a observed.Answer) bool { return a.Gone }},
		{"transcripts, no start in the ledger", observed.Agent{Transcripts: spec.Yes, LedgerRead: true, Ran: spec.No}, observed.Project{}, nil, observed.Drift{}, contract.Unknown, "no live session, and the fleet's history holds no start of it", func(a observed.Answer) bool { return a.Gone && !a.Unended }},
		{"transcripts, the ledger unread", observed.Agent{Transcripts: spec.Yes}, observed.Project{}, nil, observed.Drift{}, contract.Unknown, "no live session, and the fleet's history, which says", func(a observed.Answer) bool { return a.Gone }},
		{"transcripts unread, no start in the ledger", observed.Agent{TranscriptsWhy: "its transcripts could not be read", LedgerRead: true, Ran: spec.No}, observed.Project{}, nil, observed.Drift{}, contract.NotStarted, "", nil},
		{"transcripts and the ledger unread", observed.Agent{TranscriptsWhy: "its transcripts could not be read"}, observed.Project{}, nil, observed.Drift{}, contract.Unknown, "its transcripts could not be read", func(a observed.Answer) bool { return !a.Gone }},
		{"no transcript, the ledger unread", observed.Agent{Transcripts: spec.No}, observed.Project{}, nil, observed.Drift{}, contract.NotStarted, "", nil},
		{"transcripts, a clean end in the ledger", observed.Agent{Transcripts: spec.Yes, LedgerRead: true, Ran: spec.Yes, Clean: spec.Yes}, observed.Project{}, nil, observed.Drift{}, contract.Exited, "", nil},
		{"AdoptedDown off", observed.Agent{Binding: &state.Binding{Source: state.SourceAdopt}, LedgerRead: true, Ran: spec.Yes, Clean: spec.No}, observed.Project{}, nil, observed.Drift{}, contract.StoppedUnexpectedly, "", func(a observed.Answer) bool { return a.Unended }},
		{"AdoptedDown on", observed.Agent{Binding: &state.Binding{Source: state.SourceAdopt}, LedgerRead: true, Ran: spec.Yes, Clean: spec.No}, observed.Project{}, nil, observed.Drift{AdoptedDown: true}, contract.Exited, "", func(a observed.Answer) bool { return a.AdoptedDown && a.Unended }},
		{"several", observed.Agent{Records: []spec.SessionRead{record, record}}, observed.Project{}, nil, observed.Drift{}, contract.Unknown, "2 sessions match", func(a observed.Answer) bool { return a.Several }},
		{"binding unread, the list says idle", observed.Agent{BindingErr: errors.New("skein is not up"), Records: []spec.SessionRead{record}, Alive: spec.Yes, HasTurn: spec.Yes}, observed.Project{}, nil, observed.Drift{}, contract.Idle, "", func(a observed.Answer) bool {
			return a.Note == "its binding could not be read, so its run, step and account are unread: skein is not up"
		}},
		{"binding unread, no record", observed.Agent{BindingErr: errors.New("skein is not up"), LedgerRead: true, Ran: spec.Yes, Clean: spec.Yes}, observed.Project{}, nil, observed.Drift{}, contract.Unknown, "its binding could not be read: skein is not up", nil},
		{"live", observed.Agent{Records: []spec.SessionRead{record}, Alive: spec.Yes, HasTurn: spec.Yes}, observed.Project{}, nil, observed.Drift{}, contract.Idle, "", nil},
		{"queued", observed.Agent{Queued: true, LedgerRead: true, Ran: spec.No}, observed.Project{}, nil, observed.Drift{}, contract.Queued, "", nil},
	} {
		got := Derive(c.a, c.p, c.alive, c.d)
		if got.State != c.state || !strings.Contains(got.Why, c.why) || (c.answered != nil && !c.answered(got)) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// Untrusted is asked only of an agent that ran and did not end cleanly,
// and Session derives a session no agent claims by its record alone.
func TestUntrustedIsAskedOnlyOfAnUnendedRun(t *testing.T) {
	asked := 0
	a := observed.Agent{LedgerRead: true, Ran: spec.Yes, Clean: spec.Yes, Untrusted: func() string { asked++; return "/acme-home" }}
	if Derive(a, observed.Project{}, nil, observed.Drift{}); asked != 0 {
		t.Errorf("a clean end asked %d times", asked)
	}
	a.Clean = spec.No
	if got := Derive(a, observed.Project{}, nil, observed.Drift{}); got.State != contract.WaitingOnYou || asked != 1 {
		t.Errorf("%+v, asked %d", got, asked)
	}
	if d := Session(spec.SessionRead{Record: spec.Session{Status: spec.StatusBusy}}, spec.Yes); d.State != contract.Working {
		t.Errorf("%+v", d)
	}
}

// Machine says what it could not read, and a nil Sessions is unread, never
// an empty machine.
func TestMachineSaysWhatItCouldNotRead(t *testing.T) {
	o, unread := Machine(context.Background(), Sources{})
	if len(o.Reads) != 0 || len(unread) != 1 {
		t.Errorf("%+v %v", o, unread)
	}
	s := Sources{Sessions: func(context.Context) ([]spec.SessionRead, []string, []string) {
		return []spec.SessionRead{{Path: "1.json"}}, []string{"work: list: exit 1"}, []string{"work: exit 1"}
	}}
	o, unread = Machine(context.Background(), s)
	if len(o.Reads) != 1 || fmt.Sprint(unread) != "[work: list: exit 1]" || len(o.NoList) != 1 {
		t.Errorf("%+v %v", o, unread)
	}
	if Alive(spec.SessionRead{Err: errors.New("x")}, runs) != spec.Unread || Alive(spec.SessionRead{}, nil) != spec.Unread || Alive(spec.SessionRead{}, dead) != spec.No {
		t.Error("Alive")
	}
}

// A reading whose process is gone does not count as a
// second session beside one that may run. One of several that may run, or
// one that could not be told, is kept, and so is every reading of an agent
// whose readings are all gone.
//
// What it costs when this fails: a session record its process outlived,
// or a list entry for a pid that is gone, leaves an agent that runs
// "unknown, 2 sessions match this agent", and its stop waits on it.
func TestAGoneReadingIsNoSecondSession(t *testing.T) {
	read := func(id string, pid int) spec.SessionRead {
		return spec.SessionRead{Record: spec.Session{SessionID: id, PID: pid, Cwd: "/w"}}
	}
	by := map[int]spec.Tri{1: spec.Yes, 2: spec.No, 3: spec.Unread, 4: spec.No}
	alive := func(rd spec.SessionRead) spec.Tri { return by[rd.Record.PID] }
	p := observed.Project{Found: map[string][]spec.SessionRead{
		"runs":    {read("old", 2), read("new", 1)},
		"unread":  {read("old", 2), read("new", 1), read("odd", 3)},
		"gone":    {read("a", 2), read("b", 4)},
		"one":     {read("a", 2)},
		"nothing": nil,
	}}.Living(alive)
	for agent, want := range map[string]string{"runs": "new", "unread": "new odd", "gone": "a b", "one": "a", "nothing": ""} {
		var got []string
		for _, rd := range p.Found[agent] {
			got = append(got, rd.Record.SessionID)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %v, want %s", agent, got, want)
		}
	}
}

// deadRecord is an agent whose one session record outlived its process.
func deadRecord() observed.Agent {
	return observed.Agent{Records: []spec.SessionRead{{Record: spec.Session{PID: 4101, Status: spec.StatusBusy}}}, Alive: spec.No, LedgerRead: true}
}

// A dead record's agent reads as the ledger says its run ended (B-616).
//
// What it costs when this fails: an agent that stood down, or that crashed,
// reads unknown, and nobody knows which to look at.
func TestDeadRecord(t *testing.T) {
	t.Parallel()
	for clean, want := range map[spec.Tri]contract.State{spec.Yes: contract.Exited, spec.No: contract.StoppedUnexpectedly} {
		a := deadRecord()
		a.Ran, a.Clean = spec.Yes, clean
		if got := Derive(a, observed.Project{}, dead, observed.Drift{}); got.State != want || got.Why != "" || got.Gone {
			t.Errorf("ended clean %v: %+v, want %s", clean, got, want)
		}
	}
}

// A dead record whose end the ledger does not say is unknown, and says what
// was not read: no start of it in the history, or the history itself (R5).
// It is gone, unless its binding is unread or names a process that may run.
//
// What it costs when this fails: a guess stands for an end nobody recorded,
// or the Engine's stop waits on a process that is not there.
func TestDeadRecordSilentLedger(t *testing.T) {
	t.Parallel()
	pid := 4102
	for _, c := range []struct {
		name  string
		set   func(*observed.Agent)
		alive spec.Liveness
		why   string
		gone  bool
	}{
		{"no start", func(a *observed.Agent) { a.Ran = spec.No }, dead, "holds no start of it", true},
		{"the ledger unread", func(a *observed.Agent) { a.LedgerRead, a.LedgerErr = false, errors.New("disk gone") }, dead, "could not be read: disk gone", true},
		{"the ledger unread, unsaid", func(a *observed.Agent) { a.LedgerRead = false }, dead, "could not be read", true},
		{"its binding's process may run", func(a *observed.Agent) { a.Ran, a.Binding = spec.No, &state.Binding{PID: &pid} }, runs, "holds no start of it", false},
		{"its binding unread", func(a *observed.Agent) { a.Ran, a.BindingErr = spec.No, errors.New("skein is not up") }, dead, "holds no start of it", false},
	} {
		a := deadRecord()
		c.set(&a)
		got := Derive(a, observed.Project{}, c.alive, observed.Drift{})
		if got.State != contract.Unknown || !strings.HasPrefix(got.Why, "its last session has ended, and the fleet's history") || !strings.Contains(got.Why, c.why) || got.Gone != c.gone {
			t.Errorf("%s: %+v, want unknown, %q, gone %v", c.name, got, c.why, c.gone)
		}
	}
}
