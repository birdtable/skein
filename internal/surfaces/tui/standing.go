package tui

import (
	"strconv"

	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// restRows is f's agents that don't run, a row a state: how many, and what a
// person does about them or that there is nothing to do. A queued agent that
// needs a person is with the needs, never here too. Nothing where f's counts
// were not read, since its panel says so.
func (w World) restRows(f Fleet) []widgets.PanelRow {
	if !f.Read {
		return nil
	}
	queued := f.Queued - f.Blocked
	starts := "starts by itself, nothing for you to do"
	if queued > 1 {
		starts = "start by themselves, nothing for you to do"
	}
	switch f.Keeps {
	case KeepsYes:
	case KeepsStopped:
		starts = "won't start until you start " + f.Name
	case KeepsNot:
		starts = "waiting, and skein doesn't start this fleet's by itself"
	case KeepsUnread:
		starts = "waiting: whether skein starts them by itself is unread"
	}
	if w.Engine == EngineDown {
		starts = "waits for the Engine: start it"
		if queued > 1 {
			starts = "wait for the Engine: start it"
		}
	}
	again, asked := "start it again", "starts only when you ask"
	if f.Down > 1 {
		again = "start them again"
	}
	if f.Off > 1 {
		asked = "start only when you ask"
	}
	states := []struct {
		n        int
		word, do string
	}{{f.Down, wordDown, again}, {queued, wordQueued, starts}, {f.Off, wordOff, asked}}
	width := 0
	for _, s := range states {
		if s.n > 0 {
			width = max(width, ansi.StringWidth(strconv.Itoa(s.n)+" "+s.word))
		}
	}
	if width == 0 {
		return nil
	}
	rows := []widgets.PanelRow{{Text: "Not running", Head: true}}
	for _, s := range states {
		if s.n > 0 {
			rows = append(rows, widgets.PanelRow{Text: padTo(strconv.Itoa(s.n)+" "+s.word, width) + "   " + s.do})
		}
	}
	return rows
}
