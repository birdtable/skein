package tui

// The seconds a start under way has taken, on its row: a start that resumes a
// long conversation takes a while, and a row that never changes reads as stuck.

import (
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
)

// An elapsed is how long the start under way has run. began names the start,
// so the tick of one that ended counts nothing and asks for no other.
type elapsed struct {
	began time.Time
	ran   time.Duration
}

// tickMsg is a second gone by, at at, in the start that began at began.
type tickMsg struct{ began, at time.Time }

// count starts e from now, and asks for its first second.
func (e *elapsed) count() tea.Cmd {
	*e = elapsed{began: time.Now()}
	return tickAfter(e.began)
}

// tickAfter is the next second of the start that began at began.
func tickAfter(began time.Time) tea.Cmd {
	return tea.Tick(time.Second, func(at time.Time) tea.Msg { return tickMsg{began: began, at: at} })
}

// words is the seconds e has run, after a row's words: nothing in the first.
func (e elapsed) words() string {
	if e.ran < time.Second {
		return ""
	}
	return " " + strconv.Itoa(int(e.ran/time.Second)) + " s"
}

// tick counts msg for the start it is of, while that one runs.
func (m *Model) tick(msg tickMsg) tea.Cmd {
	for _, c := range []struct {
		e    *elapsed
		runs bool
	}{{&m.run.took, m.run.doing != ""}, {&m.engine.ran, m.engine.doing}} {
		if c.runs && c.e.began.Equal(msg.began) {
			c.e.ran = msg.at.Sub(msg.began)
			return tickAfter(msg.began)
		}
	}
	return nil
}
