package cmd

import (
	"cmp"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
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
				sendChecks(t.Context(), &roster.Formation{Project: "acme"}, envDirs(t), g.checks, nil, now)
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

// A loop asks the ledger once for a due check it can judge: sent, done or
// not missed. One whose ledger was not read, or not missed on what may not
// be all (a minute not past, an event with no row, an unread line), is asked
// again, and a restarted loop sends none twice.
func TestAJudgedCheckIsNotAskedAboutAgain(t *testing.T) { //nolint:paralleltest // serial: it swaps the binary's Book for one that counts
	t.Cleanup(inbox.Register())
	now := time.Date(2026, 12, 24, 4, 53, 0, 0, time.UTC)
	set, at := now.Add(-20*time.Minute), now.Add(-time.Minute)
	check := spec.SpoolEvent{Kind: spec.SpoolToolAfter, Session: "s1", TS: set, Data: map[string]any{spec.KeyCheck: "j1", spec.KeyCheckAt: at.Format(time.RFC3339), spec.KeyCheckPrompt: "read the run"}}
	ended := spec.SpoolEvent{Kind: spec.SpoolSessionEnd, Session: "s1", TS: set.Add(time.Minute)}
	var asks atomic.Int64
	ledger.Use(askedBook{kept, &asks})
	t.Cleanup(func() { ledger.Use(kept) })
	for _, tc := range []struct { //nolint:paralleltest // as above
		name   string
		mine   []spec.SpoolEvent
		after  time.Duration // from the check's time to the round's, a minute where 0
		do     func(t *testing.T)
		taken  bool // the unsent end gets its row once the events are read
		second int64
		sent   int
	}{
		{name: "sent", mine: []spec.SpoolEvent{check, ended}, sent: 1},
		{name: "not missed", mine: []spec.SpoolEvent{check}},
		{name: "not missed yet within the minute", mine: []spec.SpoolEvent{check}, after: 59 * time.Second, second: 1},
		{name: "not missed with its end taken in since the events were read", mine: []spec.SpoolEvent{check}, second: 1, taken: true},
		{name: "not missed with its end unsent", mine: []spec.SpoolEvent{check}, second: 1, do: func(t *testing.T) {
			t.Helper()
			e := ended
			e.ID, e.Project, e.Agent = "e1", "acme", "builder"
			if _, err := unsent.Hold(envDirs(t).State, e); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "not missed with an unread line", mine: []spec.SpoolEvent{check}, second: 1, do: func(*testing.T) {
			ledger.Use(unreadLine{askedBook{kept, &asks}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolatedDirs(t)
			ledger.Use(askedBook{kept, &asks})
			if tc.do != nil {
				tc.do(t)
			}
			now := at.Add(cmp.Or(tc.after, time.Minute))
			var g fleet
			g.gatherChecks("builder", tc.mine, now)
			took := func() {}
			if tc.taken {
				e := ended
				e.ID, e.Project, e.Agent = "e1", "acme", "builder"
				sent, err := unsent.Hold(envDirs(t).State, e)
				if err != nil {
					t.Fatal(err)
				}
				took = sent
			}
			for i := range g.checks {
				g.checks[i].before = statusread.ReadUnsent(envDirs(t).State, "acme", now)
			}
			took()
			round := func(j judgedChecks) int64 {
				asks.Store(0)
				sendChecks(t.Context(), &roster.Formation{Project: "acme"}, envDirs(t), g.checks, j, now)
				return asks.Load()
			}
			judged := judgedChecks{}
			if n := round(judged); n != 1 {
				t.Errorf("the first round asked %d times, want 1", n)
			}
			if n := round(judged); n != tc.second {
				t.Errorf("the second round asked %d times, want %d", n, tc.second)
			}
			if n := round(judgedChecks{}); n != 1 {
				t.Errorf("a restarted loop asked %d times, want 1", n)
			}
			notes, _, err := inbox.Held(envDirs(t), "acme", "builder")
			if err != nil || len(notes) != tc.sent {
				t.Errorf("%d notes, want %d: %v %v", len(notes), tc.sent, notes, err)
			}
			judged.forget(set.Add(time.Second))
			if len(judged) != 0 {
				t.Errorf("a check no events reach is still kept: %v", judged)
			}
		})
	}
	t.Run("the ledger unread", func(t *testing.T) {
		isolatedDirs(t)
		ledger.Use(noLedger{kept})
		var g fleet
		g.gatherChecks("builder", []spec.SpoolEvent{check, ended}, now)
		judged := judgedChecks{}
		sendChecks(t.Context(), &roster.Formation{Project: "acme"}, envDirs(t), g.checks, judged, now)
		if len(judged) != 0 {
			t.Errorf("a check whose ledger was not read is kept as judged: %v", judged)
		}
	})
}

// unreadLine is a Book with a line no reader can read.
type unreadLine struct{ askedBook }

func (u unreadLine) Lines(d paths.Dirs, project string) ([]ledger.Line, int, error) {
	lines, _, err := u.askedBook.Lines(d, project)
	return lines, 1, err
}

// noLedger is a Book that can't be read.
type noLedger struct{ *ledger.Memory }

func (noLedger) Lines(paths.Dirs, string) ([]ledger.Line, int, error) {
	return nil, 0, errors.New("unread")
}

func line(t *testing.T, action string, at time.Time) {
	t.Helper()
	if err := ledger.Append(envDirs(t), ledger.Line{At: at, Project: "acme", Agent: "builder", Action: action}); err != nil {
		t.Fatal(err)
	}
}
