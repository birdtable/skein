package state

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func rec(status string) *spec.SessionRead {
	return &spec.SessionRead{Path: "1.json", Record: spec.Session{PID: 1, Cwd: "/w/builder", Status: status}}
}

// The table of the eleven states, one row each, and the rows that must come
// out Unknown rather than as a guess.
func TestEachStateComesFromWhatD4Says(t *testing.T) {
	cases := []struct {
		name string
		f    Facts
		want contract.State
	}{
		{"busy", Facts{Record: rec("busy"), Alive: spec.Yes}, contract.Working},
		{"waiting", Facts{Record: rec("waiting"), Alive: spec.Yes}, contract.WaitingOnYou},
		{"idle", Facts{Record: rec("idle"), Alive: spec.Yes, HasTurn: spec.Yes}, contract.Idle},
		{"idle with the transcript unread", Facts{Record: rec("idle"), Alive: spec.Yes}, contract.Idle},
		{"a record with no turn yet", Facts{Record: rec("idle"), Alive: spec.Yes, HasTurn: spec.No}, contract.Starting},
		{"a launcher entry and no record", Facts{LauncherLive: spec.Yes}, contract.Starting},
		{"held for the cap", Facts{Queued: true}, contract.Queued},
		{"stand-down sent", Facts{Record: rec("busy"), Alive: spec.Yes, StanddownSent: spec.Yes}, contract.StandingDown},
		{"held by a person's stop", Facts{Held: true, Queued: true}, contract.Held},
		{"ended clean", Facts{EndedClean: spec.Yes}, contract.Exited},
		{"ended without a stand-down", Facts{EndedClean: spec.No}, contract.StoppedUnexpectedly},
		{"a stale record, ended clean", Facts{Record: rec("busy"), Alive: spec.No, EndedClean: spec.Yes}, contract.Exited},
		{"a throwaway cleaned up", Facts{Instance: true, DoneLogged: true}, contract.Done},
		{"never ran, both read", Facts{EverRan: spec.No}, contract.NotStarted},
		{"never ran, but held for the cap", Facts{EverRan: spec.No, Queued: true}, contract.Queued},
		{"never ran, but held", Facts{EverRan: spec.No, Held: true}, contract.Held},
		{"the ledger not read", Facts{EverRan: spec.Unread}, contract.Unknown},
		{"a stale record, never ran", Facts{Record: rec("busy"), Alive: spec.No, EverRan: spec.No}, contract.NotStarted},
		{"started into an untrusted folder", Facts{EverRan: spec.Yes, EndedClean: spec.No, Untrusted: "/r"}, contract.WaitingOnYou},
		{"untrusted, but ended clean", Facts{EverRan: spec.Yes, EndedClean: spec.Yes, Untrusted: "/r"}, contract.Exited},
		{"untrusted, but a live record", Facts{Record: rec("busy"), Alive: spec.Yes, Untrusted: "/r"}, contract.Working},

		{"a record that could not be read", Facts{Record: &spec.SessionRead{Path: "1.json", Err: errors.New("unexpected end of JSON input")}, Alive: spec.Yes}, contract.Unknown},
		{"a pid not checked", Facts{Record: rec("idle")}, contract.Unknown},
		{"a status skein does not know", Facts{Record: rec("thinking"), Alive: spec.Yes}, contract.Unknown},
		{"no status", Facts{Record: rec(""), Alive: spec.Yes}, contract.Unknown},
		{"nothing read at all", Facts{}, contract.Unknown},
	}
	for _, c := range cases {
		got := Derive(c.f)
		if got.State != c.want {
			t.Errorf("%s: %s (%s), want %s", c.name, got.State, got.Why, c.want)
		}
		if got.State == contract.Unknown && got.Why == "" {
			t.Errorf("%s: unknown with no reason", c.name)
		}
	}
}

// An unreadable record is unknown, never idle, even
// when everything else about the agent looks quiet.
func TestAnUnreadableRecordIsNeverIdle(t *testing.T) {
	f := Facts{Record: &spec.SessionRead{Path: "1.json", Err: errors.New("bad")}, Alive: spec.Yes, HasTurn: spec.Yes, EndedClean: spec.Yes}
	if got := Derive(f); got.State != contract.Unknown || !strings.Contains(got.Why, "could not be read") {
		t.Errorf("%+v", got)
	}
}

// The legend draws contract.All(): the eleven states, and Unknown, the lack
// of a reading, never among them. A solid disc (Running) is a session that
// is up, the five states that say one is and no other: not started,
// queued, held and the ended ones are hollow, and Unknown is neither.
func TestTheElevenStatesAreEleven(t *testing.T) {
	all := contract.All()
	if len(all) != 11 || slices.Contains(all, contract.Unknown) {
		t.Errorf("the legend is %v: the eleven, and unknown is not one of them", all)
	}
	up := map[contract.State]bool{contract.Working: true, contract.WaitingOnYou: true, contract.Idle: true, contract.Starting: true, contract.StandingDown: true}
	for _, s := range append(all, contract.Unknown) {
		if s.Running() != up[s] {
			t.Errorf("%s drawn running %v, want %v", s, s.Running(), up[s])
		}
	}
}

// A selftest of the table above: a Derive that reads an unread ledger
// as never ran, or an unread anything as idle, must fail it. Each planted
// mutation is caught by at least one row.
func TestTheTableCatchesUnreadReadAsAFact(t *testing.T) {
	for name, mutant := range map[string]func(Facts) contract.Derived{
		"unread ledger is not started": func(f Facts) contract.Derived {
			if f.EverRan == spec.Unread && f.Record == nil && !f.Queued && !f.Held && f.EndedClean == spec.Unread && f.LauncherLive != spec.Yes {
				return contract.Derived{State: contract.NotStarted}
			}
			return Derive(f)
		},
		"unread pid is idle": func(f Facts) contract.Derived {
			if f.Record != nil && f.Alive == spec.Unread {
				return contract.Derived{State: contract.Idle}
			}
			return Derive(f)
		},
	} {
		caught := false
		for _, f := range []Facts{{EverRan: spec.Unread}, {}, {Record: rec("idle")}} {
			if got := mutant(f); got.State != contract.Unknown {
				caught = true
			}
		}
		if !caught {
			t.Errorf("the mutation %q was not caught", name)
		}
	}
}

// A live record's session takes its state from its last
// hook event first, and names the hook as its source. A hook event of
// another session, of a dead record's, a session's end, or a kind or why
// the rule does not know says nothing, and the record says, naming itself.
// A wait answered by a tool call is working again, whatever its why, so a
// list still saying "dialog open" after an account's dialog says nothing
// then; a stand-down sent wins over the hook.
//
// What it costs when this fails: status and the view show a session
// waiting on a person after the person answered, idle in a turn, or a
// hook's word on a session that is no longer the agent's.
func TestAHookEventIsTheFirstWordOnALiveSession(t *testing.T) {
	live := func(status string) *spec.SessionRead {
		r := rec(status)
		r.Record.SessionID, r.Source = "s1", spec.SourceList
		return r
	}
	dialog := func() *spec.SessionRead {
		r := live(spec.StatusWaiting)
		r.Record.WaitingFor = "dialog open"
		return r
	}
	hook := func(kind, detail string, after bool) *contract.HookReading {
		return &contract.HookReading{Session: "s1", Kind: kind, Detail: detail, ToolAfter: after}
	}
	cases := []struct {
		name string
		f    Facts
		want contract.Derived
	}{
		{"a turn started", Facts{Record: live(spec.StatusIdle), Alive: spec.Yes, Hook: hook(contract.HookTurnStart, "", false)}, contract.Derived{State: contract.Working, Source: contract.SourceHook}},
		{"a turn ended", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: hook(contract.HookTurnEnd, "", true)}, contract.Derived{State: contract.Idle, Source: contract.SourceHook}},
		{"a turn failed", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: hook(contract.HookTurnError, "", false)}, contract.Derived{State: contract.Idle, Source: contract.SourceHook}},
		{"a session started, no turn yet", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, HasTurn: spec.No, Hook: hook(contract.HookSessionStart, "", false)}, contract.Derived{State: contract.Starting, Source: contract.SourceHook}},
		{"a permission asked", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: hook(contract.HookAttention, "permission", false)}, contract.Derived{State: contract.WaitingOnYou, Note: "permission prompt", Source: contract.SourceHook}},
		{"a question asked", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: hook(contract.HookAttention, "question", false)}, contract.Derived{State: contract.WaitingOnYou, Note: "question", Source: contract.SourceHook}},
		{"an elicitation", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: hook(contract.HookAttention, "elicitation", false)}, contract.Derived{State: contract.WaitingOnYou, Note: "elicitation", Source: contract.SourceHook}},
		{"a wait answered", Facts{Record: live(spec.StatusWaiting), Alive: spec.Yes, Hook: hook(contract.HookAttention, "permission", true)}, contract.Derived{State: contract.Working, Source: contract.SourceHook}},
		{"idle at its prompt", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: hook(contract.HookAttention, "idle", false)}, contract.Derived{State: contract.Idle, Source: contract.SourceHook}},
		{"a stand-down sent", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, StanddownSent: spec.Yes, Hook: hook(contract.HookTurnStart, "", false)}, contract.Derived{State: contract.StandingDown, Source: contract.SourceHook}},
		{"another session's", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: &contract.HookReading{Session: "s2", Kind: contract.HookTurnEnd}}, contract.Derived{State: contract.Working, Source: spec.SourceList}},
		{"a session's end", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: hook(contract.HookSessionEnd, "", false)}, contract.Derived{State: contract.Working, Source: spec.SourceList}},
		{"a kind it does not know", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: hook("Stop", "", false)}, contract.Derived{State: contract.Working, Source: spec.SourceList}},
		{"a why it does not know", Facts{Record: live(spec.StatusBusy), Alive: spec.Yes, Hook: hook(contract.HookAttention, "auth_success", false)}, contract.Derived{State: contract.Working, Source: spec.SourceList}},
		{"a why it does not know, a tool after it", Facts{Record: dialog(), Alive: spec.Yes, Hook: hook(contract.HookAttention, "auth_success", true)}, contract.Derived{State: contract.Working, Source: contract.SourceHook}},
		{"a why it does not know, nothing after it", Facts{Record: dialog(), Alive: spec.Yes, Hook: hook(contract.HookAttention, "auth_success", false)}, contract.Derived{State: contract.WaitingOnYou, Note: "dialog open", Source: spec.SourceList}},
		{"idle, then a tool", Facts{Record: live(spec.StatusIdle), Alive: spec.Yes, Hook: hook(contract.HookAttention, "idle", true)}, contract.Derived{State: contract.Working, Source: contract.SourceHook}},
		{"no hook read", Facts{Record: live(spec.StatusWaiting), Alive: spec.Yes}, contract.Derived{State: contract.WaitingOnYou, Source: spec.SourceList}},
		{"a dead record", Facts{Record: live(spec.StatusBusy), Alive: spec.No, EndedClean: spec.No, Hook: hook(contract.HookTurnStart, "", false)}, contract.Derived{State: contract.StoppedUnexpectedly}},
		{"liveness unread", Facts{Record: live(spec.StatusBusy), Alive: spec.Unread, Hook: hook(contract.HookTurnStart, "", false)},
			contract.Derived{State: contract.Unknown, Why: "could not tell whether the session's process is still the one that wrote its record"}},
	}
	for _, c := range cases {
		if got := Derive(c.f); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	r := live(spec.StatusBusy)
	r.Source = spec.SourceRecord
	if got := Derive(Facts{Record: r, Alive: spec.Yes}); got.Source != spec.SourceRecord {
		t.Errorf("a record's state names %q", got.Source)
	}
	if got := Derive(Facts{EverRan: spec.No}); got.Source != "" {
		t.Errorf("no session spoke, and the state names %q", got.Source)
	}
}
