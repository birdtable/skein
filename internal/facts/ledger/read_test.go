package ledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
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
		{nil, time.Time{}},
	} {
		if got := LastRan(c.lines, "lead-1"); !got.Equal(c.want) {
			t.Errorf("%+v: %v, want %v", c.lines, got, c.want)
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

// A line past MaxLine is passed over and counted in bad, and
// the lines after it are read; a torn last line is counted too. Before
// lines.From, an over-long line ended the read with bufio.ErrTooLong.
//
// What it costs when this fails: one long line hides every line after it
// from status and the plan, or a torn tail reads as a clean log.
func TestReadPassesOverALongLineAndCountsIt(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	p, err := Path(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	ok := func(agent string) string {
		return `{"schema":2,"at":"2026-12-03T09:00:00Z","project":"acme","agent":"` + agent + `","action":"started","reason":"r"}` + "\n"
	}
	long := `{"schema":2,"at":"2026-12-03T09:00:00Z","project":"acme","agent":"x","action":"started","reason":"` + strings.Repeat("x", MaxLine) + `"}` + "\n"
	body := ok("hub") + long + ok("builder-2") + `{"schema":2,"at":`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, bad, err := Read(d, "acme")
	if err != nil || bad != 2 || len(got) != 2 || got[0].Agent != "hub" || got[1].Agent != "builder-2" {
		t.Fatalf("%v bad %d %+v", err, bad, got)
	}
}
