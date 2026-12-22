package ledger

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A park is a close, so the agent it put down reads as exited, never
// as stopped unexpectedly, and a start after it is a new session.
//
// What it costs when this fails: a parked agent is drawn as a crash, amber
// in the view and in status, when nothing went wrong.
func TestAParkEndsASessionAsACloseDoes(t *testing.T) {
	cases := []struct {
		name      string
		actions   []string
		ran, done spec.Tri
	}{
		{"parked", []string{Started, Parked}, spec.Yes, spec.Yes},
		{"closed", []string{Started, Closed}, spec.Yes, spec.Yes},
		{"started again", []string{Started, Parked, Resumed}, spec.Yes, spec.No},
		{"never started", []string{Parked}, spec.No, spec.Unread},
	}
	for _, c := range cases {
		var lines []Line
		for _, a := range c.actions {
			lines = append(lines, Line{Agent: "b", Action: a})
		}
		if ran, done := Ended(lines, "b"); ran != c.ran || done != c.done {
			t.Errorf("%s: ran %v clean %v, want %v %v", c.name, ran, done, c.ran, c.done)
		}
	}
}

// How a run ended, for the resume rule: asked or parked is not
// finished, a close that found exit 0 is, and a close that found another
// status, or none, is a crash looked at late.
//
// What it costs when this fails: a crashed agent whose pane skein closed
// starts fresh and loses its conversation.
func TestEndingTellsAFinishedAgentFromACrashAndAParkedOne(t *testing.T) {
	zero, one := 0, 1
	start := Line{Agent: "a", Action: Started}
	for _, c := range []struct {
		name            string
		after           []Line
		asked, finished bool
	}{
		{"nothing since the start", nil, false, false},
		{"asked, then closed clean", []Line{{Action: Requested}, {Action: Closed}}, true, false},
		{"parked", []Line{{Action: Parked}}, true, false},
		{"closed dead with exit 0", []Line{{Action: Closed, Exit: &zero}}, false, true},
		{"closed dead with exit 1", []Line{{Action: Closed, Exit: &one}}, false, false},
		{"closed dead, status unread", []Line{{Action: Closed}}, false, false},
		{"exit 0 after an ask is still asked", []Line{{Action: Requested}, {Action: Closed, Exit: &zero}}, true, false},
	} {
		lines := []Line{start}
		for _, l := range c.after {
			l.Agent = "a"
			lines = append(lines, l)
		}
		if asked, finished := Ending(lines, "a"); asked != c.asked || finished != c.finished {
			t.Errorf("%s: asked %v finished %v, want %v %v", c.name, asked, finished, c.asked, c.finished)
		}
	}
	// an earlier run's end is forgotten by the next start
	if asked, finished := Ending([]Line{{Agent: "a", Action: Requested}, start}, "a"); asked || finished {
		t.Errorf("a start clears the last run's end: %v %v", asked, finished)
	}
}

// An agent's last run is its last start, resume or adoption that no
// line of skein's ended since, and no other agent's line ends it.
//
// What it costs when this fails: a session a host reboot killed after its
// start is read as one that exited on its own, and the plan sleeps it.
func TestLastRanIsAStartNothingEndedSince(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 28, 0, 23, 0, 0, time.UTC)
	started := Line{Agent: "lead-1", Action: Started, At: at}
	for _, c := range []struct {
		lines []Line
		want  time.Time
	}{
		{[]Line{started}, at},
		{[]Line{started, {Agent: "lead-1", Action: Resumed, At: at.Add(time.Hour)}}, at.Add(time.Hour)},
		{[]Line{started, {Agent: "lead-1", Action: Closed, At: at.Add(time.Hour)}}, time.Time{}},
		{[]Line{started, {Agent: "lead-1", Action: Parked, At: at.Add(time.Hour)}}, time.Time{}},
		{[]Line{started, {Agent: "builder-2", Action: Closed, At: at.Add(time.Hour)}}, at},
		{[]Line{started, {Agent: "lead-1", Action: Relinked, At: at.Add(time.Hour)}}, at},
		{nil, time.Time{}},
	} {
		if got := LastRan(c.lines, "lead-1"); !got.Equal(c.want) {
			t.Errorf("%+v: %v, want %v", c.lines, got, c.want)
		}
	}
}

// A relink's account is the run's until its next start: the last relinked
// line since the start, "" before any and after a start or resume.
//
// What it costs when this fails: a switch is relinked every round, or a
// new run carries its last run's link and is never relinked.
func TestLastRelinkedIsTheRunsLastRelink(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 28, 0, 23, 0, 0, time.UTC)
	started := Line{Agent: "lead-1", Action: Started, At: at}
	relinked := func(acct string) Line { return Line{Agent: "lead-1", Action: Relinked, Account: acct} }
	for _, c := range []struct {
		lines []Line
		want  string
	}{
		{[]Line{started}, ""},
		{[]Line{started, relinked("second")}, "second"},
		{[]Line{started, relinked("second"), relinked("first")}, "first"},
		{[]Line{started, relinked("second"), {Agent: "lead-1", Action: Resumed}}, ""},
		{[]Line{started, {Agent: "builder-2", Action: Relinked, Account: "second"}}, ""},
	} {
		if got := RunsOf(c.lines, "lead-1").Relinked; got != c.want {
			t.Errorf("%+v: %q, want %q", c.lines, got, c.want)
		}
	}
}

// A run's tries to link it are counted for the account they were made on,
// with the last one's reason: a link, a start or another account begins the
// count again, and a start's line names the account it ran on.
//
// What it costs when this fails: skein types into a session every round, or
// gives an agent up for an account it never tried.
func TestTheTriesToLinkARunAreCountedByAccount(t *testing.T) {
	t.Parallel()
	line := func(action, acct, why string) Line {
		return Line{Agent: "lead-1", Action: action, Account: acct, Reason: why}
	}
	started, no := line(Started, "first", ""), line(Unlinked, "second", "no link was seen")
	for _, c := range []struct {
		lines []Line
		want  RemoteLinks
	}{
		{[]Line{started}, RemoteLinks{RanOn: "first"}},
		{[]Line{started, no, no}, RemoteLinks{RanOn: "first", UnlinkedOn: "second", Unlinks: 2, UnlinkWhy: "no link was seen"}},
		{[]Line{started, no, no, line(Unlinked, "third", "why")}, RemoteLinks{RanOn: "first", UnlinkedOn: "third", Unlinks: 1, UnlinkWhy: "why"}},
		{[]Line{started, no, line(Relinked, "second", "")}, RemoteLinks{RanOn: "first", Relinked: "second"}},
		{[]Line{started, no, line(Resumed, "second", "")}, RemoteLinks{RanOn: "second"}},
		{[]Line{started, {Agent: "builder-2", Action: Unlinked, Account: "second"}}, RemoteLinks{RanOn: "first"}},
	} {
		if got := RemoteLinksOf(c.lines, "lead-1"); got != c.want {
			t.Errorf("%+v: %+v, want %+v", c.lines, got, c.want)
		}
	}
}

// A guard's decision about an agent leaves what its run's lines say.
//
// What it costs when this fails: the first guarded call after a start makes
// the agent read as one that never ran, and one after a close opens it again.
func TestADecisionLineEndsNoRunAndOpensNoClose(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 28, 0, 23, 0, 0, time.UTC)
	decided := Line{Agent: "lead-1", Action: spec.LedgerDecision, At: at.Add(time.Minute)}
	started := []Line{{Agent: "lead-1", Action: Started, At: at}, decided}
	if got := LastRan(started, "lead-1"); !got.Equal(at) {
		t.Errorf("started, then a decision: last ran %v, want %v", got, at)
	}
	closed := []Line{{Agent: "lead-1", Action: Closed, At: at}, decided}
	if !ClosedSince(closed, "lead-1") {
		t.Error("closed, then a decision: reads as open")
	}
}

// Unended is the run of starts back to the last one skein ended: starts
// with no close between them count, a close, a park, an asked stand-down or
// an expiry clears them, and another agent's lines are not this one's.
//
// What it costs when this fails: the restart bound holds an agent that
// stood down cleanly between its starts, or never holds one that dies.
func TestUnendedCountsTheStartsSinceSkeinLastEndedARun(t *testing.T) {
	t.Parallel()
	at := func(m int) time.Time { return time.Date(2026, 12, 9, 1, m, 0, 0, time.UTC) }
	line := func(m int, agent, action string) Line { return Line{At: at(m), Agent: agent, Action: action} }
	lines := []Line{
		line(0, "hub", Started), line(1, "hub", Closed),
		line(2, "hub", Started), line(3, "lead-1", Started), line(4, "hub", Resumed), line(5, "hub", Queued), line(6, "hub", Started),
	}
	if got := Unended(lines, "hub"); len(got) != 3 || !got[0].Equal(at(2)) || !got[2].Equal(at(6)) {
		t.Errorf("starts since the close: %v", got)
	}
	for _, end := range []string{Closed, Parked, Requested, Expired} {
		if got := Unended(append(lines, line(7, "hub", end)), "hub"); got != nil {
			t.Errorf("%s ended the last run, and: %v", end, got)
		}
	}
}

// A note posted to an agent, the count of one from outside its chain, one
// left held or dropped, and what a focus on the agent held say nothing of
// its run, nor do a guard's answer, a budget's warning, a probe's failure and
// an event the Engine was not told of: the walks and the index answer of its last start and its close
// what they answered before the line.
//
// What it costs when this fails: an agent sent any note since its start is
// no longer known to have run, so a reboot that took it down is not read as
// a crash and nothing restarts it, and restart_after counts from no start;
// and one closed, then sent a note, is closed again every round.
func TestANoteChangesNothingTheLedgerSaysOfARun(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	started := []Line{{Seq: 1, Hash: "1", At: at, Agent: "lead-1", Action: Started}}
	closed := append(slices.Clone(started), Line{Seq: 2, Hash: "2", At: at.Add(time.Minute), Agent: "lead-1", Action: Closed})
	for _, note := range []string{Sent, spec.LedgerOutOfChain, NoteLeft, Dropped, WithYou,
		spec.LedgerDecision, spec.LedgerBudgetWarned, spec.LedgerProbeFailed, spec.LedgerProbeUnread, Missed} {
		for name, before := range map[string][]Line{"started": started, "closed": closed} {
			n := len(before) + 1
			after := append(slices.Clone(before), Line{Seq: int64(n), Hash: "note", At: at.Add(time.Hour), Agent: "lead-1", Action: note})
			if got, want := LastRan(after, "lead-1"), LastRan(before, "lead-1"); !got.Equal(want) {
				t.Errorf("%s, then %s: last ran %v, want %v as before the note", name, note, got, want)
			}
			if got, want := ClosedSince(after, "lead-1"), ClosedSince(before, "lead-1"); got != want {
				t.Errorf("%s, then %s: closed %v, want %v as before the note", name, note, got, want)
			}
			x := &Index{agents: map[string]*folds{}}
			fed(t, x, after)
			answersAsWalks(t, x, after, name+", then "+note)
		}
	}
}
