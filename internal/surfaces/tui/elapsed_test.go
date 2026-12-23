package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// answered is how cmd ends: of a start and its seconds, the start's answer.
func answered(cmd tea.Cmd) tea.Msg {
	msg := cmd()
	if both, ok := msg.(tea.BatchMsg); ok {
		return both[0]()
	}
	return msg
}

// The row of a start that resumes counts its seconds while it runs, and a
// second of a start that ended counts nothing.
//
// What it costs when this fails: a resume of a long conversation reads as
// stuck, and a person asks for it again or leaves.
func TestAResumingRowCountsItsSeconds(t *testing.T) {
	t.Parallel()
	h := &recordingHand{hold: Hold{Starts: true, Resumes: true}, dids: []Did{{OK: true}}}
	m := handModel(h)
	run := m.Update(pressed(m)())
	view := func() string { return uitest.Run(uitest.ModelScreen(m), 80, 24).Frame }
	if f := view(); !strings.Contains(f, "Starting api-fixer-2, with its last") || strings.Contains(f, " 0 s") {
		t.Errorf("the resume under way is not said, or counts before a second:\n%s", f)
	}
	second := tickMsg{began: m.run.took.began, at: m.run.took.began.Add(12 * time.Second)}
	if next := m.Update(second); next == nil {
		t.Error("a start under way asks for no next second")
	}
	if f := view(); !strings.Contains(f, "conversation… 12 s") {
		t.Errorf("the row does not carry the seconds:\n%s", f)
	}
	m.Update(answered(run))
	if next := m.Update(second); next != nil {
		t.Error("a start that ended still counts")
	}
}

// A whole fleet's start counts its seconds on its own row.
//
// What it costs when this fails: a fleet that resumes many agents shows one
// row that never changes.
func TestAFleetsStartCountsItsSeconds(t *testing.T) {
	t.Parallel()
	h := &recordingHand{dids: []Did{{OK: true, Says: "started 3"}}}
	w := stoppedAcme(5)
	m := New(widgets.Look{Plain: true}).Reading(t.Context(), nil).Showing(w).Acting(h)
	m.openFleet("acme")
	uitest.Run(uitest.ModelScreen(m), 80, 24)
	pressed(m)
	m.Update(tickMsg{began: m.engine.ran.began, at: m.engine.ran.began.Add(75 * time.Second)})
	if f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame; !strings.Contains(f, "Starting acme… 75 s") {
		t.Errorf("the fleet's row does not carry the seconds:\n%s", f)
	}
}
