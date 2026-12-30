package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A seat closed over its one-shot's time is sent the prompt once, with the
// time it was due; a running seat, a stood-down one, a stopped one and a
// dropped check are sent nothing, and one still ahead sets a clock (R1).
func TestAClosedSeatsScheduledCheckIsSentAtItsTime(t *testing.T) { //nolint:paralleltest // inbox.Register and isolatedDirs are the process's
	t.Cleanup(inbox.Register())
	now := time.Date(2026, 12, 24, 4, 53, 0, 0, time.UTC)
	set, at := now.Add(-20*time.Minute), now.Add(-time.Minute)
	event := func(kind, session string, ts time.Time, data map[string]any) spec.SpoolEvent {
		return spec.SpoolEvent{Kind: kind, Session: session, TS: ts, Data: data}
	}
	check := event(spec.SpoolToolAfter, "s1", set, map[string]any{spec.KeyCheck: "j1", spec.KeyCheckAt: at.Format(time.RFC3339), spec.KeyCheckPrompt: "read the run"})
	ended := event(spec.SpoolSessionEnd, "s1", set.Add(time.Minute), nil)
	for _, tc := range []struct { //nolint:paralleltest // the cases share the process environment and inbox
		name string
		mine []spec.SpoolEvent
		do   func(t *testing.T)
		sent int
	}{
		{name: "parked", mine: []spec.SpoolEvent{check, ended}, sent: 1},
		{name: "a fresh session in its seat", mine: []spec.SpoolEvent{check, event(spec.SpoolSessionStart, "s2", set.Add(time.Minute), nil)}, sent: 1},
		{name: "resumed only after its time", mine: []spec.SpoolEvent{check, ended, event(spec.SpoolSessionStart, "s1", at.Add(time.Second), nil)}, sent: 1},
		{name: "parked with no session end told", mine: []spec.SpoolEvent{check}, sent: 1, do: func(t *testing.T) {
			t.Helper()
			line(t, ledger.Parked, set.Add(time.Minute))
		}},
		{name: "running", mine: []spec.SpoolEvent{check}},
		{name: "resumed before its time", mine: []spec.SpoolEvent{check, ended, event(spec.SpoolSessionStart, "s1", at.Add(-time.Minute), nil)}},
		{name: "stood down", mine: []spec.SpoolEvent{check, ended}, do: func(t *testing.T) {
			t.Helper()
			line(t, ledger.Closed, set.Add(time.Minute))
		}},
		{name: "stopped", mine: []spec.SpoolEvent{check, ended}, do: func(t *testing.T) {
			t.Helper()
			if err := holdsOf(envDirs(t), "acme").HoldStopped(t.Context(), []string{"builder"}, "operator", set.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "dropped by CronDelete", mine: []spec.SpoolEvent{check, event(spec.SpoolToolAfter, "s1", set.Add(time.Second), map[string]any{spec.KeyCheckDropped: "j1"}), ended}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolatedDirs(t)
			if tc.do != nil {
				tc.do(t)
			}
			// two rounds, the second as after a restart with the note taken
			var got []inbox.Note
			for range 2 {
				var g fleet
				g.gatherChecks("builder", tc.mine, now)
				sendChecks(t.Context(), &roster.Formation{Project: "acme"}, envDirs(t), g.checks, now)
				notes, mark, err := inbox.Held(envDirs(t), "acme", "builder")
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, notes...)
				if err := inbox.TakeTo(t.Context(), envDirs(t), "acme", "builder", mark); err != nil {
					t.Fatal(err)
				}
			}
			if len(got) != tc.sent {
				t.Fatalf("%d notes, want %d: %v", len(got), tc.sent, got)
			}
			if tc.sent > 0 && (!strings.Contains(got[0].Text, "due at 2026-12-24 04:52Z") || !strings.Contains(got[0].Text, "read the run")) {
				t.Errorf("note: %q", got[0].Text)
			}
		})
	}
	var g fleet
	g.gatherChecks("builder", []spec.SpoolEvent{check}, set)
	if len(g.checks) != 0 || len(g.clocks) != 1 || !g.clocks[0].At.Equal(at) {
		t.Errorf("a check still ahead: due %v, clocks %v", g.checks, g.clocks)
	}
}

func line(t *testing.T, action string, at time.Time) {
	t.Helper()
	if err := ledger.Append(envDirs(t), ledger.Line{At: at, Project: "acme", Agent: "builder", Action: action}); err != nil {
		t.Fatal(err)
	}
}
