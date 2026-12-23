package tui

// The rows of one agent's start that select: those that make room for it or
// queue it, those that try it again, and what a person can do with the agent
// once it went through.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A runPick is one row of the starting panel that selects: what it does, its
// words, what is said beside them, and the key bar's word for ↵.
type runPick struct {
	kind             runKind
	text, says, verb string
}

// A runKind is what such a row does.
type runKind int

const (
	runPause  runKind = iota // pause an idle agent, then start the one asked for
	runQueue                 // the start alone, which waits
	runAgain                 // the start again, after one that failed
	runPaused                // a start of the agent paused for it
	runTalk                  // into the session of the agent started
	runTeam                  // its team in the tree
	runStop                  // stand it down again
)

// picksNow is the rows of the starting panel that select, none while a step
// runs.
func (m *Model) picksNow() []runPick {
	r := m.run
	switch {
	case r.doing != "" || r.hold.Agent == "" && !r.ended():
		return nil
	case r.ended() && r.retry && r.paused != "":
		return []runPick{{runAgain, wordAgain, "", "try again"}, {runPaused, "Start " + r.paused + " again", "", wordStart}}
	case r.ended() && r.retry:
		return []runPick{{runAgain, wordAgain, "", "try again"}}
	case r.sent:
		return m.sentPicks()
	case r.ended():
		return nil
	}
	var out []runPick
	for _, a := range r.hold.Idle {
		p := runPick{kind: runPause, text: "Pause " + a.Name + " and start " + r.agent, verb: "pause and start"}
		if a.Since != nil {
			p.says = a.Name + " is idle " + age(r.hold.At.Sub(*a.Since))
		}
		out = append(out, p)
	}
	return append(out, runPick{runQueue, "Queue it", m.queueSays(), "queue"})
}

// queueSays is when a start that is queued now is made: by itself only where
// skein starts the fleet's queue.
func (m *Model) queueSays() string {
	f, _ := m.world.find(m.run.fleet)
	switch {
	case f.Keeps == KeepsNot:
		return "waits: skein doesn't start " + m.run.fleet + "'s queue"
	case f.Keeps == KeepsStopped:
		return "waits: skein stopped starting " + m.run.fleet + "'s queue"
	case len(m.run.hold.Limits) == 0:
		return "starts by itself once it can"
	}
	return "starts by itself when room frees"
}

// sentPicks is what a person can do with an agent whose start went through.
func (m *Model) sentPicks() []runPick {
	r := m.run
	var out []runPick
	if _, can := m.hand.(Enterer); can {
		out = append(out, runPick{runTalk, "Talk to " + r.agent, r.in, VerbTalk})
	}
	if says := m.teamSays(); says != "" {
		out = append(out, runPick{runTeam, "Its team …", says, wordOpen})
	}
	if m.hasScreen(Need{Fleet: r.fleet, Agent: r.agent}) {
		out = append(out, runPick{runStop, "Stop", "", names.Last(names.Stop)})
	}
	return out
}

// teamSays counts the agent started and everyone below it by where each
// stands, "" where it leads nobody or the roster was not read.
func (m *Model) teamSays() string {
	if m.roster.Fleet != m.run.fleet || !m.roster.Read {
		return ""
	}
	in := map[string]bool{m.run.agent: true}
	for grew := true; grew; {
		grew = false
		for _, a := range m.roster.Members {
			if in[a.Lead] && !in[a.Name] {
				in[a.Name], grew = true, true
			}
		}
	}
	if len(in) == 1 {
		return ""
	}
	waiting := m.roster.waitingOn(m.run.agent)
	counts, order := map[string]int{}, []string{wordStarting, wordRunning, "waiting", wordDown, wordQueued, "on demand", "held by you", wordOff, wordUnread}
	for _, a := range m.roster.Members {
		word := candidate{Member: a}.state()
		switch {
		case !in[a.Name]:
			continue
		case a.Name == m.run.agent && !m.isUp() || a.Status == StatusRunning && m.world.starts(m.run.fleet, a.Name):
			word = wordStarting
		case a.Name == m.run.agent || a.Status == StatusRunning:
			word = wordRunning
		case slices.Contains(waiting, a.Name):
			word = "waiting"
		}
		counts[word]++
	}
	var parts []string
	for _, w := range order {
		if counts[w] > 0 {
			parts = append(parts, strconv.Itoa(counts[w])+" "+w)
		}
	}
	return strconv.Itoa(len(in)) + ": " + strings.Join(parts, ", ")
}

// runRows is how many rows of the starting panel select.
func (m *Model) runRows() int { return len(m.picksNow()) }

// runPicked is the row selected, false for none.
func (m *Model) runPicked() (runPick, bool) {
	ps := m.picksNow()
	if len(ps) == 0 {
		return runPick{}, false
	}
	return ps[min(m.run.sel, len(ps)-1)], true
}

// pickRows is the rows that select, what is said beside each in a column.
func (m *Model) pickRows() []widgets.PanelRow {
	ps := m.picksNow()
	width := 0
	for _, p := range ps {
		width = max(width, ansi.StringWidth(p.text))
	}
	var rows []widgets.PanelRow
	for i, p := range ps {
		text := p.text
		if p.says != "" {
			text = padTo(text, max(width, pickAt)) + "    " + p.says
		}
		rows = append(rows, widgets.PanelRow{Text: text, Sel: i == min(m.run.sel, len(ps)-1)})
	}
	return rows
}

// pickAt is the least room such a row's words take before what is said of it.
const pickAt = 24
