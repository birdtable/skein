package state

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A turn that ended on background tasks the runtime still runs, a shell running
// a gate or a subagent writing its records, is work, named with the runtime's
// own count, after the runtime's nudge that the session sits idle too. It stays
// work while the session last did something under BackgroundReach before
// the moment asked about, a subagent's tool event among them; past that, or
// with no background task, it is idle from when it came to its prompt. A
// turn started since, or a turn's end the read did not hold, says nothing
// of background work.
//
// What it costs when this fails: a seat waiting on its own gate reads idle
// and its lead is told it idles, or a seat that left a watcher running
// reads working for good and is never stood down idle.
func TestATurnEndedOnBackgroundTasksIsWork(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 1, 6, 39, 0, 0, time.UTC)
	live := rec(spec.StatusIdle)
	live.Record.SessionID, live.Source = "s1", spec.SourceList
	reading := func(kind, why string, background int, tool, asked time.Duration) *contract.HookReading {
		h := &contract.HookReading{Session: "s1", Kind: kind, Detail: why, At: at, Turn: contract.HookTurnEnd, TurnAt: at,
			Background: background, Asked: at.Add(asked)}
		if kind == contract.HookAttention {
			h.At = at.Add(time.Minute) // the runtime nudges a minute after the turn's end
		}
		if tool > 0 {
			h.Tool = at.Add(tool)
		}
		return h
	}
	works := func(note string) contract.Derived {
		return contract.Derived{State: contract.Working, Note: note, Source: contract.SourceHook}
	}
	idle := contract.Derived{State: contract.Idle, Source: contract.SourceHook}
	cases := []struct {
		name  string
		h     *contract.HookReading
		want  contract.Derived
		since time.Time
	}{
		{"a shell runs", reading(contract.HookTurnEnd, "", 1, 0, 5*time.Minute), works("its background task runs"), at},
		{"three run, after the nudge", reading(contract.HookAttention, "idle", 3, 0, 20*time.Minute), works("3 background tasks run"), at},
		{"a subagent wrote since", reading(contract.HookAttention, "idle", 1, 25*time.Minute, 50*time.Minute), works("its background task runs"), at.Add(25 * time.Minute)},
		{"quiet past the reach", reading(contract.HookTurnEnd, "", 1, 0, contract.BackgroundReach), idle, at},
		{"quiet past the reach since a subagent's last", reading(contract.HookAttention, "idle", 1, 10*time.Minute, 10*time.Minute+contract.BackgroundReach), idle, at.Add(10 * time.Minute)},
		{"no background task", reading(contract.HookAttention, "idle", 0, 0, 5*time.Minute), idle, at},
		{"no moment asked", reading(contract.HookTurnEnd, "", 1, 0, 0), idle, at},
	}
	for _, c := range cases {
		if c.name == "no moment asked" {
			c.h.Asked = time.Time{}
		}
		if got := Derive(Facts{Record: live, Alive: spec.Yes, Hook: c.h}); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
		if got := c.h.Prompted(); !got.Equal(c.since) {
			t.Errorf("%s: came to its prompt at %v, want %v", c.name, got, c.since)
		}
	}

	started := &contract.HookReading{Session: "s1", Kind: contract.HookAttention, Detail: "idle", At: at, Turn: contract.HookTurnStart,
		TurnAt: at.Add(-time.Hour), Background: 0, Asked: at.Add(time.Minute)}
	if got := Derive(Facts{Record: live, Alive: spec.Yes, Hook: started}); got != idle || !started.Prompted().Equal(at) {
		t.Errorf("a nudge with no turn's end read is idle from the nudge: %+v since %v", got, started.Prompted())
	}
	unread := &contract.HookReading{Session: "s1", Kind: contract.HookTurnEnd, At: at, Background: 0, Asked: at.Add(time.Minute)}
	if got := Derive(Facts{Record: live, Alive: spec.Yes, Hook: unread}); got != idle || !unread.Prompted().Equal(at) {
		t.Errorf("an Engine that reads no Turns says idle from the turn's end: %+v since %v", got, unread.Prompted())
	}
}
