package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/names"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Since is what happened in a fleet from the last time a person looked at
// it in the app: Looked is that time, zero where no one has, and Read when
// this was read, which the next look counts from. Why is what could not be
// read: said, never nothing happened (R5).
type Since struct {
	Fleet        string
	Looked, Read time.Time
	Failed       []Happened // skein's own actions that failed, newest first
	Refused      []Happened // and those it refused
	Exited       []string   // the agents whose session ended
	Why          string
	NotOwned     bool // Why is that the Engine does not own the fleet, so nothing is kept of it
}

// A Happened is one action of skein's on an agent, "" for the fleet, and why
// it failed or was refused.
type Happened struct {
	Agent, Reason string
	At            time.Time
	Start         bool // the action was a start
}

// Looks reads what happened in a fleet since a person last looked, and moves
// that time. The command wires it; with neither, the app says nothing of it.
type Looks struct {
	Since func(ctx context.Context, fleet string) Since
	Mark  func(ctx context.Context, fleet string, at time.Time) error
}

// Looking is m saying on a fleet's overview what happened since the person
// last looked, through l, under the context Reading gave.
func (m *Model) Looking(l Looks) *Model {
	m.looks = l
	return m
}

// sinceMsg is what happened in a fleet, read.
type sinceMsg struct{ since Since }

// readSince is the command that reads what happened in the fleet whose
// overview is on show, nil on any other screen.
func (m *Model) readSince() tea.Cmd {
	src, parent, fleet := m.looks.Since, m.ctx, m.fleet
	if src == nil || parent == nil || m.screen != ScreenFleet {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		return sinceMsg{src(ctx, fleet)}
	}
}

// mark is the command that moves fleet's last look to when what happened
// there was read, as its overview is left: nil where that was not read whole,
// so nothing a person has not seen is passed over.
func (m *Model) mark(fleet string) tea.Cmd {
	put, parent, s := m.looks.Mark, m.ctx, m.since
	m.since = Since{}
	if put == nil || parent == nil || s.Fleet != fleet || s.Why != "" || s.Read.IsZero() {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		if err := put(ctx, fleet, s.Read); err != nil {
			return ErrMsg{err}
		}
		return nil
	}
}

// sinceRows is what happened in f since the person last looked, in one line of
// counts: its run log screen says each. No row where nothing did, or before the
// first look, and the reason where it could not be read.
func (m *Model) sinceRows(f Fleet) []widgets.PanelRow {
	s := m.since
	if s.Fleet != f.Name {
		return nil
	}
	if s.NotOwned {
		in := ""
		if f.Dir != "" {
			in = " in " + f.Dir
		}
		return m.wrap("What happened since you last looked isn't kept: skein isn't looking after this fleet. Run "+
			names.Tool+" "+names.Up+in+".", true)
	}
	if s.Why != "" {
		return m.wrap("What happened since you last looked is unread: "+s.Why, true)
	}
	line := s.line()
	if line == "" {
		return nil
	}
	return m.says(line, false)
}

// line is s in one line, "" where nothing happened or nobody had looked.
func (s Since) line() string {
	starts := 0
	for _, h := range s.Failed {
		if h.Start {
			starts++
		}
	}
	other := "action"
	if starts > 0 {
		other = "other action"
	}
	var parts []string
	for _, p := range []struct {
		n           int
		what, ended string
	}{{starts, wordStart, " failed"}, {len(s.Failed) - starts, other, " failed"}, {len(s.Refused), "action", " refused"}, {len(s.Exited), "agent", " exited"}} {
		if p.n > 0 {
			parts = append(parts, many(p.n, p.what)+p.ended)
		}
	}
	if len(parts) == 0 || s.Looked.IsZero() {
		return ""
	}
	return "Since " + lookedAt(s.Looked, s.Read) + ": " + strings.Join(parts, ", ") + " · see the run log"
}

// each is what happened by name: each failure and refusal with its reason, and
// who exited.
func (s Since) each() []string {
	if s.line() == "" {
		return nil
	}
	out := []string{"Since " + lookedAt(s.Looked, s.Read)}
	for _, h := range slices.Concat(s.Failed, s.Refused) {
		line := h.Reason
		if h.Agent != "" {
			line = h.Agent + ": " + line
		}
		out = append(out, line)
	}
	if len(s.Exited) > 0 {
		out = append(out, strings.Join(s.Exited, ", ")+" exited")
	}
	return out
}

// lookedAt is at as a person says it on the day of now: the clock alone, and
// its day before it on another.
func lookedAt(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	if at.Format(time.DateOnly) == now.Format(time.DateOnly) {
		return at.Format("15:04")
	}
	return at.Format("2 Jan 15:04")
}
