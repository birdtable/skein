package tui

import (
	"slices"
	"strconv"
	"time"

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
	for _, l := range f.Waits {
		queued -= l.N
	}
	starts := "starts by itself, nothing for you to do"
	if queued > 1 {
		starts = "start by themselves, nothing for you to do"
	}
	switch f.Keeps {
	case KeepsYes:
	case KeepsStopped, KeepsNot:
		starts = "won't start until you start " + f.Name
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
	type state struct {
		n        int
		word, do string
	}
	states := []state{{f.Down, wordDown, again}, {queued, wordQueued, starts}}
	for _, l := range f.Waits {
		wait := "waits"
		if l.N > 1 {
			wait = "wait"
		}
		states = append(states, state{l.N, wordQueued, wait + " for " + l.Lead + ", which is " + l.How + ": start " + l.Lead})
	}
	states = append(states, state{f.Off, wordOff, asked})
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

// runRows is f's agents that run, a row each: who, its state and for how
// long. One that needs a person is with the needs, never here too.
func (w World) runRows(f Fleet) []widgets.PanelRow {
	head := "Running, nothing for you to do"
	if w.Engine == EngineDown {
		head = "Open, waiting for the Engine: start it"
	}
	rows := []widgets.PanelRow{{Text: head, Head: true}}
	needs := w.needsOf(f.Name)
	runs := slices.DeleteFunc(slices.Clone(f.Runs), func(r AtWork) bool {
		return slices.ContainsFunc(needs, func(n Need) bool { return n.Agent == r.Agent })
	})
	if len(runs) == 0 {
		return nil
	}
	name, state := 0, 0
	for _, r := range runs {
		name, state = max(name, ansi.StringWidth(r.Agent)), max(state, ansi.StringWidth(r.State))
	}
	for _, r := range runs {
		line := padTo(r.Agent, name) + "   " + r.State
		if r.Since != nil && !w.At.IsZero() {
			long := "for " + age(w.At.Sub(*r.Since))
			if w.At.Sub(*r.Since) < time.Minute {
				long = "since just now"
			}
			line = padTo(r.Agent, name) + "   " + padTo(r.State, state) + "   " + long
		}
		rows = append(rows, widgets.PanelRow{Text: line})
	}
	return rows
}
