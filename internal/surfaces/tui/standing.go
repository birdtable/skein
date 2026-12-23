package tui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// idle is whether f was read whole and none of its agents runs, waits or fell.
func (f Fleet) idle() bool {
	return f.Read && f.Agents > 0 && f.Running == 0 && f.Unread == 0 && f.Queued == 0 && f.Down == 0
}

// others is how many of f's agents don't run, where its overview has a row of
// them: none for one that is idle, whose first sentence says it.
func (f Fleet) others() int {
	if !f.Read || f.idle() {
		return 0
	}
	return f.Queued + f.Off + f.Down
}

// othersLabel is that row's name.
func (f Fleet) othersLabel() string { return "Not running " + strconv.Itoa(f.others()) + " …" }

// othersSay is what f's agents that don't run do: those that fell by name, or
// counted past two, and the rest together; with none down, the counts.
func (f Fleet) othersSay() string {
	var rest []string
	if f.Queued > 0 {
		rest = append(rest, strconv.Itoa(f.Queued)+" "+wordQueued)
	}
	if f.Off > 0 {
		rest = append(rest, strconv.Itoa(f.Off)+" "+wordOff)
	}
	if f.Down == 0 {
		return strings.Join(rest, " · ")
	}
	down := strconv.Itoa(f.Down) + " " + wordDown
	if n := len(f.DownNames); n == f.Down && n <= 2 {
		down = listed(f.DownNames) + " " + wordDown
	}
	switch {
	case f.Queued > 0 && f.Off > 0:
		return down + " · the rest wait or are off"
	case f.Queued > 0:
		return down + " · the rest wait"
	case f.Off > 0:
		return down + " · the rest are off"
	}
	return down
}

// An otherGroup is one row of the agents that don't run: which of them, "" for
// all, its label and what is said of them.
type otherGroup struct{ key, label, says string }

// otherGroups is the rows of f's agents that don't run: one for them all, a row
// each for those that wait, are off and are down once its start ended, and none
// where that failed for one, whose own rows come first.
func (m *Model) otherGroups(f Fleet) []otherGroup {
	end := m.endOn(f)
	switch {
	case f.others() == 0, len(end.failed(f)) > 0:
		return nil
	case end == nil:
		return []otherGroup{{label: f.othersLabel(), says: f.othersSay()}}
	}
	var out []otherGroup
	add := func(n int, key, mark, says string) {
		if n > 0 {
			out = append(out, otherGroup{key, mark + strconv.Itoa(n) + " " + key + " …", says})
		}
	}
	add(f.Queued, wordQueued, "", "start by themselves as their leads come up")
	add(f.Off, wordOff, "", "stopped or paused; they start only when asked")
	add(f.Down, wordDown, "✗ ", f.downSays())
	return out
}

// downSays is who of f fell, and that skein did not start them again.
func (f Fleet) downSays() string {
	if len(f.DownNames) != f.Down {
		return "not restarted"
	}
	who := some(f.DownNames)
	if f.Down == 1 && !f.DownAt.IsZero() {
		who += " exited " + f.DownAt.Local().Format("15:04")
	}
	return who + ", not restarted"
}

// quietRuns is f's agents that run and need nobody.
func (w World) quietRuns(f Fleet) []AtWork {
	needs := w.needsOf(f.Name)
	return slices.DeleteFunc(slices.Clone(f.Runs), func(r AtWork) bool {
		return slices.ContainsFunc(needs, func(n Need) bool { return n.Agent == r.Agent })
	})
}

// agentsAt is where what is said of f's agents starts on its overview: past the
// longest name in the list, and the row of those that don't run.
func (w World) agentsAt(f Fleet) int {
	at := 0
	for _, r := range f.Runs {
		at = max(at, ansi.StringWidth(r.Agent))
	}
	for _, n := range w.needsOf(f.Name) {
		at = max(at, ansi.StringWidth(n.who(true)))
	}
	if f.others() > 0 {
		at = max(at, ansi.StringWidth(f.othersLabel()))
	}
	return at
}

// agentRows is f's agents as its overview lists them: under Needs you those that
// don't run and need a person, then those that run, the ones that need a person
// first, with why, and the rest in one row.
func (m *Model) agentRowsOf(f Fleet) (needy, running []widgets.PanelRow) {
	w := m.worldBut(f)
	at, groups, broken := w.agentsAt(f), m.otherGroups(f), len(m.endOn(f).failed(f)) > 0
	on, _ := m.overOn()
	sel := func(p overPick) bool { return on.key() == p.key() && on.kind == p.kind }
	needs := func(ns []Need) []widgets.PanelRow {
		var rows []widgets.PanelRow
		for i, l := range w.needLinesAt(ns, true, m.width-6, at) {
			rows = append(rows, widgets.PanelRow{Text: l, Sel: sel(overPick{kind: overNeed, need: ns[i]})})
		}
		return rows
	}
	down, up := w.needsApart(f.Name)
	if len(down) > 0 {
		needy = append([]widgets.PanelRow{{Text: needsHead, Head: true}}, needs(down)...)
	}
	running = needs(up)
	quiet, state := w.quietRuns(f), 0
	for _, r := range quiet {
		state = max(state, ansi.StringWidth(r.State))
	}
	for _, r := range quiet {
		text := padTo(r.Agent, at) + "   " + r.State
		if long := w.atItFor(r); long != "" {
			text = padTo(r.Agent, at) + "   " + padTo(r.State, state) + "   " + long
		}
		running = append(running, widgets.PanelRow{Text: text, Sel: sel(overPick{kind: overRun, run: r.Agent})})
	}
	if len(running) > 0 {
		head := "Running " + strconv.Itoa(f.Running)
		if broken {
			head = "Running"
		}
		if w.Engine == EngineDown {
			head = "Open, waiting for the Engine: start it"
		}
		running = append([]widgets.PanelRow{{Text: head, Head: true}}, running...)
	}
	if len(groups) > 0 && groups[0].key != "" {
		running = append(running, widgets.PanelRow{Text: strings.TrimSuffix(f.othersLabel(), " …"), Head: true})
	}
	for _, g := range groups {
		running = append(running, widgets.PanelRow{Text: padTo(g.label, at) + "   " + g.says, Sel: sel(overPick{kind: overOthers, group: g.key})})
	}
	return needy, running
}

// atItFor is how long r has been in its state, "" where nothing said.
func (w World) atItFor(r AtWork) string {
	if r.Since == nil || w.At.IsZero() {
		return ""
	}
	if long := w.At.Sub(*r.Since); long >= time.Minute {
		return "for " + age(long)
	}
	return "since just now"
}

// waitsOn is what a person must know of f's queued agents beyond their count:
// that nobody could read whether skein starts them, that they wait for the
// Engine, and the lead each waits for that only a person starts. "" for none.
func (w World) waitsOn(f Fleet) []string {
	var out []string
	queued := f.Queued - f.Blocked
	for _, l := range f.Waits {
		wait := "agents wait"
		if l.N == 1 {
			wait = "agent waits"
		}
		out = append(out, strconv.Itoa(l.N)+" queued "+wait+" for "+l.Lead+", which is "+l.How+": start "+l.Lead+".")
		queued -= l.N
	}
	switch {
	case !f.Read || queued <= 0:
	case w.Engine == EngineDown:
		out = append(out, "Queued agents wait for the Engine: start it.")
	case f.Keeps == KeepsUnread:
		out = append(out, "Whether skein starts the queued agents by itself is unread.")
	}
	return out
}
