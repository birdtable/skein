package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// sinceModel is the app on acme's overview, what happened there s, and the
// looks it marks.
func sinceModel(s Since) (*Model, *[]time.Time) {
	var marks []time.Time
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(fourFleets()).Reading(context.Background(), nil).Looking(Looks{
		Since: func(context.Context, string) Since { return s },
		Mark: func(_ context.Context, _ string, at time.Time) error {
			marks = append(marks, at)
			return nil
		},
	})
	m.Update(sinceMsg{s})
	return m, &marks
}

// An overview counts what failed, what was refused and who exited since the
// person last looked, in one line, and nothing where nothing did or nobody had
// looked; the run log says each with its reason. A reading that failed is said.
//
// What it costs when this fails: a start that failed overnight goes unseen,
// or an unread ledger reads as a quiet night.
func TestTheOverviewSaysWhatHappenedSinceYouLastLooked(t *testing.T) {
	t.Parallel()
	draw := func(s Since) string {
		m, _ := sinceModel(s)
		return uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
	}
	looked := time.Date(2026, 12, 15, 19, 42, 0, 0, time.Local)
	s := Since{Fleet: "acme", Looked: looked, Read: looked.Add(time.Hour), Exited: []string{"tester"},
		Failed: []Happened{{Agent: "web-lead", Reason: "its folder could not be made", Start: true}}, Refused: []Happened{{Agent: "scribe", Reason: "unsaved work"}}}
	f := draw(s)
	uitest.Golden(t, "since-80", f)
	has(t, inLine(f), "Since 19:42: 1 start failed, 1 action refused, 1 agent exited · see the run log")
	m, _ := sinceModel(s)
	uitest.Run(uitest.ModelScreen(m), 80, 24)
	m.openRunLog()
	m.seeRunLog(runLogMsg{fleet: "acme", read: true, lines: []string{"NOW (web-lead): at work"}})
	has(t, m.View(), "NOW (web-lead): at work", "Since 19:42", "web-lead: its folder could not be made", "scribe: unsaved work", "tester exited")
	other := s
	other.Failed = []Happened{{Agent: "hub", Reason: "telling its lead"}, s.Failed[0], {Agent: "hub", Reason: "its hooks"}}
	if got := other.line(); !strings.HasPrefix(got, "Since 19:42: 1 start failed, 2 other actions failed, ") {
		t.Errorf("failures that are no start read as %q", got)
	}
	first := s
	first.Looked = time.Time{}
	for name, quiet := range map[string]Since{"nothing happened": {Fleet: "acme", Looked: looked, Read: looked}, "the first look": first} {
		if f := draw(quiet); strings.Contains(f, "Since ") {
			t.Errorf("with %s the overview says something did:\n%s", name, f)
		}
	}
	if f := draw(Since{Fleet: "acme", Why: "the Engine did not answer"}); !strings.Contains(f, "is unread: the Engine did not answer") {
		t.Errorf("a reading that failed is not said:\n%s", f)
	}
	notOwned := Since{Fleet: "acme", Why: "not owned", NotOwned: true}
	f = strings.Join(strings.Fields(strings.ReplaceAll(draw(notOwned), "│", " ")), " ") // the line wraps in its panel
	if !strings.Contains(f, "isn't kept: skein isn't looking after this fleet. Run skein fleet start.") || strings.Contains(f, "not owned") {
		t.Errorf("a fleet the Engine does not own, its folder unknown, is not said in plain words:\n%s", f)
	}
	m, _ = sinceModel(notOwned)
	uitest.Run(uitest.ModelScreen(m), 80, 24) // a model has no width to wrap at until it is drawn
	var line []string
	for _, r := range m.sinceRows(Fleet{Name: "acme", Dir: "~/acme"}) {
		line = append(line, r.Text)
	}
	if got := strings.Join(line, " "); !strings.HasSuffix(got, "Run skein fleet start in ~/acme.") {
		t.Errorf("the line does not name the fleet's folder: %q", got)
	}
}

// Leaving an overview, or quitting on it, moves the last look to when what
// happened was read, and one that was not read moves nothing.
//
// What it costs when this fails: something that happened while the overview
// was open, or that nobody could read, is passed over for good.
func TestOnlyWhatWasReadMovesTheLastLook(t *testing.T) {
	t.Parallel()
	read := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		key  tea.KeyPressMsg
		why  string
		want int
	}{
		{"esc", tea.KeyPressMsg{Code: tea.KeyEscape}, "", 1},
		{"unread", tea.KeyPressMsg{Code: tea.KeyEscape}, "no answer", 0},
		{"a move", tea.KeyPressMsg{Code: tea.KeyDown}, "", 0},
	} {
		m, marks := sinceModel(Since{Fleet: "acme", Read: read, Why: c.why})
		if cmd := m.Update(c.key); cmd != nil {
			cmd()
		}
		if len(*marks) != c.want || c.want == 1 && !(*marks)[0].Equal(read) {
			t.Errorf("%s: the last look moved to %v", c.name, *marks)
		}
	}
	m, _ := sinceModel(Since{Fleet: "acme", Read: read})
	if cmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"}); cmd == nil || !m.quitting {
		t.Error("q does not quit")
	} else if mark := m.mark("acme"); mark != nil {
		t.Error("quitting did not take the last look")
	}
}
