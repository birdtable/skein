package tui

// Stopping a fleet: the standing-down screen, live, a line an agent as each
// stands down or says why it is not down yet (frame 6.2), its end (6.3), and
// the screen after it where an agent keeps running with work it could not
// save, whose first way out changes nothing (6.4).

import (
	"context"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Stand is how far one agent's stand-down got.
type Stand int

// The stands: not down yet, stood down, and kept running with work it could
// not save (R3).
const (
	StandWaiting Stand = iota
	StandDown
	StandKept
)

// A StopLine is one agent's line as its fleet stops: Words says how it stood
// down ("clean, pushed"), why it is not down yet ("finishing its turn, then
// it stands down"), or why it keeps running ("can't push: origin refused it").
type StopLine struct {
	Agent string
	Stand Stand
	Words string
}

// A Stopper stops fleet, telling each agent's line every time it changes, and
// returns once every agent is down or kept: an error is a stop refused whole.
type Stopper func(ctx context.Context, fleet string, told func(StopLine)) error

// Standing is what a stop of a fleet would do, as its R3 readings say: Down
// of its running agents stand down, and Unsaved, by name, stay up with work
// not saved.
type Standing struct {
	Down    int
	Unsaved []string
}

// Words is the Stop row's words for s: "stands 6 down; none has unsaved
// work", or "stands 4 down; 2 have unsaved work and stay up".
func (s Standing) Words() string {
	down := "stands " + strconv.Itoa(s.Down) + " down"
	switch len(s.Unsaved) {
	case 0:
		return down + "; none has unsaved work"
	case 1:
		return down + "; 1 has unsaved work and stays up"
	}
	return down + "; " + strconv.Itoa(len(s.Unsaved)) + " have unsaved work and stay up"
}

// A Choice is a way out the kept screen offers for the agent kept running.
type Choice int

// The choices, in the order offered: the first changes nothing.
const (
	ChoiceLeave Choice = iota
	ChoiceTalk
	ChoicePark
)

// A Chooser does c for agent of fleet: Talk opens its session, Park parks it.
type Chooser func(ctx context.Context, fleet, agent string, c Choice) error

// stopping is one fleet's stop as the app shows it: each agent's line in the
// order first told, whether it ended, and when.
type stopping struct {
	fleet string
	lines []StopLine
	ended bool
	at    time.Time
}

// set is s with l in the place of its agent's line, or after the others.
func (s *stopping) set(l StopLine) {
	for i := range s.lines {
		if s.lines[i].Agent == l.Agent {
			s.lines[i] = l
			return
		}
	}
	s.lines = append(s.lines, l)
}

// count is how many of s's agents are at st.
func (s *stopping) count(st Stand) int {
	n := 0
	for _, l := range s.lines {
		if l.Stand == st {
			n++
		}
	}
	return n
}

// kept is the first agent kept running, "" for none.
func (s *stopping) kept() string {
	for _, l := range s.lines {
		if l.Stand == StandKept {
			return l.Agent
		}
	}
	return ""
}

// stopLineMsg is one agent's line, and the wait for the next.
type stopLineMsg struct {
	line StopLine
	next tea.Cmd
}

// stopEndMsg is the stop ended: err refused it whole.
type stopEndMsg struct{ err error }

// stop starts fleet's stop through m's stopper on the standing-down screen:
// none where m has none.
func (m *Model) stop(fleet string) tea.Cmd {
	if m.stopper == nil || m.ctx == nil {
		return nil
	}
	m.screen, m.fleet, m.stopping = ScreenStopping, fleet, &stopping{fleet: fleet}
	lines, ended := make(chan StopLine), make(chan error, 1)
	stopper, ctx := m.stopper, m.ctx
	go func() {
		ended <- stopper(ctx, fleet, func(l StopLine) { lines <- l })
		close(lines)
	}()
	var wait tea.Cmd
	wait = func() tea.Msg {
		if l, ok := <-lines; ok {
			return stopLineMsg{line: l, next: wait}
		}
		return stopEndMsg{err: <-ended}
	}
	return wait
}

// stopped takes the stop's end: the kept screen where an agent keeps
// running, else the standing-down screen says it stopped.
func (m *Model) stopped(err error) {
	s := m.stopping
	s.ended, s.at = true, m.now()
	if err != nil {
		m.err = err.Error()
	}
	if s.kept() != "" && m.screen == ScreenStopping {
		m.screen, m.sel = ScreenKept, int(ChoiceLeave)
	}
}

// choose does the kept screen's selected choice for its agent: Leave goes
// back to the fleet's overview, and so does the others' end.
func (m *Model) choose() tea.Cmd {
	c, agent, fleet := Choice(m.sel), m.stopping.kept(), m.stopping.fleet
	m.screen, m.sel = ScreenFleet, 0
	if c == ChoiceLeave || m.chooser == nil {
		return nil
	}
	chooser, ctx := m.chooser, m.ctx
	return func() tea.Msg { return ErrMsg{Err: chooser(ctx, fleet, agent, c)} }
}

// stoppingRows is the standing-down screen: a line an agent, live, and what
// happens next; once every agent stood down, when it stopped.
func (m *Model) stoppingRows() []widgets.PanelRow {
	s := m.stopping
	if s.ended && s.count(StandKept) == 0 {
		return []widgets.PanelRow{{Text: "✓ Stopped at " + s.at.Format("15:04") + ". Everything was clean and pushed."}}
	}
	rows := []widgets.PanelRow{{}, {Text: "Standing " + s.fleet + " down"}, {}}
	width := 0
	for _, l := range s.lines {
		width = max(width, len(l.Agent))
	}
	busy := ""
	for _, l := range s.lines {
		mark := map[Stand]string{StandWaiting: "…", StandDown: "✓", StandKept: "✗"}[l.Stand]
		rows = append(rows, widgets.PanelRow{Text: "  " + l.Agent + strings.Repeat(" ", width-len(l.Agent)+3) + mark + " " + l.Words, Dim: l.Stand == StandWaiting})
		if l.Stand == StandWaiting && busy == "" {
			busy = l.Agent
		}
	}
	rows = append(rows, widgets.PanelRow{}, widgets.PanelRow{Text: "The Engine stops keeping " + s.fleet + ": nothing restarts until you start it."})
	if busy != "" {
		rows = append(rows, widgets.PanelRow{Text: "You can quit: " + busy + " finishes on its own.", Dim: true})
	}
	return rows
}

// keptRows is the kept screen: who stood down, who keeps running and why,
// and the ways out, each keeping the work, the one that changes nothing
// selected first.
func (m *Model) keptRows() []widgets.PanelRow {
	s := m.stopping
	var rows []widgets.PanelRow
	if n := s.count(StandDown); n > 0 {
		rows = append(rows, widgets.PanelRow{Text: "✓ " + strconv.Itoa(n) + " stood down, clean and pushed."})
	}
	for _, l := range s.lines {
		if l.Stand == StandKept {
			rows = append(rows, widgets.PanelRow{Text: "✗ " + l.Agent + " " + l.Words + ". It keeps running, so nothing is lost."})
		}
	}
	agent := s.kept()
	choices := [][2]string{
		{"Leave it running", "its work is kept"},
		{"Talk to " + agent, "its session"},
		{"Park it", "closes it; keeps its folder and conversation"},
	}
	rows = append(rows, widgets.PanelRow{})
	for i, c := range choices {
		rows = append(rows, widgets.PanelRow{Text: c[0] + strings.Repeat(" ", max(24-len(c[0]), 2)) + c[1], Sel: i == m.sel})
	}
	return rows
}
