package tui

// What a person can choose on a page of This computer: the Engine's start, its
// log, its start at login, its restart and its stop, whichever the page has. The arrows move
// between those in sight, and past them by a line where the page is longer
// than the screen.

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The rows of a page that can be chosen, beside one that opens a page of its
// own, which goes by its name.
const (
	pickStart   = "\x00start"
	pickRestart = "\x00restart"
	pickStop    = "\x00stop"
	pickLogin   = "\x00login"
	pickKeep    = "\x00keep"
	pickRun     = "\x00run "
)

// restartLine is the command that restarts the Engine.
func restartLine() []string { return names.Argv(names.EngineRestart) }

// pick is what l is chosen as, "" for a line that can't be: what acts on the
// Engine is a person's alone, a start for while it is down and the others for
// while it is not.
func (m *Model) pick(l MacLine) string {
	acts := m.hand != nil && m.ctx != nil
	switch down := m.engineRow() == 1; {
	case l.Page != nil:
		return l.Opens
	case l.Start && down && !m.engine.doing:
		return pickStart
	case l.Restart && acts && !down && !m.engine.doing:
		return pickRestart
	case l.Stop && acts && !down && !m.engine.doing:
		return pickStop
	case l.Login && acts && !m.engine.doing:
		return pickLogin
	case l.Keep && acts:
		return pickKeep
	case l.Run != nil && acts && m.macRun.page == "":
		return pickRun + l.Text
	}
	return ""
}

// pickedOn is what is chosen on the page p, its first until a person moves, ""
// where it has nothing to choose.
func (m *Model) pickedOn(p *MacPage) string {
	first := ""
	for _, l := range slices.Concat(p.Lines, m.slowLines(p)) {
		switch at := m.pick(l); {
		case at == "":
		case at == m.macPick:
			return at
		case first == "":
			first = at
		}
	}
	return first
}

// onPick is whether at is chosen on the page open, and in sight.
func (m *Model) onPick(at string) bool {
	p := m.page()
	return p != nil && m.pickedOn(p) == at && m.pageOn()
}

// macOpensOn is the page ↵ opens from the page open, "" for none.
func (m *Model) macOpensOn() string {
	p := m.page()
	if p == nil || !m.pageOn() {
		return ""
	}
	at := m.pickedOn(p)
	if slices.ContainsFunc(p.Lines, func(l MacLine) bool { return l.Page != nil && l.Opens == at }) {
		return at
	}
	return ""
}

// openSub opens the page named to, at its end where it reads from there.
func (m *Model) openSub(to string) {
	m.macSub, m.macTop, m.macPick = strings.Join(append(m.subs(), to), pageSep), 0, ""
	if p := m.page(); p != nil && p.AtEnd {
		m.macTop = len(m.pageRows(p))
	}
}

// movePage moves what is chosen on the page p to the next that is in sight,
// and where there is none the page by a line.
func (m *Model) movePage(p *MacPage, a keys.Action) {
	_, at := m.pageLayout(p)
	top, tall := m.pageTop(), m.height-frameRows
	on := slices.IndexFunc(at, func(c pageChoice) bool { return c.name == m.pickedOn(p) })
	step := 1
	if a == keys.Up {
		step = -1
	}
	for i := on + step; i >= 0 && i < len(at); i += step {
		if at[i].row >= top && at[i].row < top+tall {
			m.macPick = at[i].name
			return
		}
	}
	if over := m.pageOver(); over > 0 {
		m.macTop = keys.Selection{Row: top}.Move(a, over+1, 1).Row
	}
}

// A pageChoice is one row of a page that can be chosen, and where it is.
type pageChoice struct {
	name string
	row  int
}

// pageMoves is whether ↑ and ↓ do anything on the page open.
func (m *Model) pageMoves() bool {
	p := m.page()
	if p == nil {
		return false
	}
	_, at := m.pageLayout(p)
	return len(at) > 1 || m.pageOver() > 0
}

// pageEnter is what ↵ does on the page open, in a word, "" for nothing.
func (m *Model) pageEnter() string {
	switch {
	case m.canStartEngine():
		return names.Last(names.EngineStart)
	case m.onStop():
		return names.Last(names.EngineStop)
	case m.onPick(pickRestart):
		return names.Last(names.EngineRestart)
	case m.onPick(pickLogin):
		return names.Last(m.loginVerb())
	case m.onPick(pickKeep):
		return "keep everything"
	case m.runsOn() != nil:
		return "delete"
	case m.macOpensOn() != "":
		return wordOpen
	}
	return ""
}

// runsOn is the command of the row chosen on the page open, nil where the row
// chosen runs none or is out of sight.
func (m *Model) runsOn() []string {
	p := m.page()
	if p == nil {
		return nil
	}
	for _, l := range m.slowLines(p) {
		if l.Run != nil && m.onPick(pickRun+l.Text) {
			return l.Run
		}
	}
	return nil
}

// A pageRun is a page's command under way, and how the last one on the page
// ended.
type pageRun struct {
	page, told, on string
}

// ranMsg is how a page's command ended.
type ranMsg struct {
	page string
	did  Did
}

// runOnPage runs line for the page open, which is read again once it ends.
func (m *Model) runOnPage(line []string) tea.Cmd {
	page, hand, ctx := m.macPage, m.hand, m.ctx
	m.macRun = pageRun{page: page}
	return func() tea.Msg { return ranMsg{page: page, did: hand.Run(ctx, line)} }
}

// ranOnPage takes how a page's command ended, and reads the page again.
func (m *Model) ranOnPage(msg ranMsg) tea.Cmd {
	m.macRun = pageRun{told: sentence(msg.did.Says), on: msg.page}
	delete(m.macSlow, msg.page)
	if m.screen != ScreenMac || m.macPage != msg.page {
		return nil
	}
	return m.readSlow()
}

// restartEngine restarts the Engine. It asks nothing: it comes back by itself,
// and no agent is touched.
func (m *Model) restartEngine() tea.Cmd {
	m.engine = engineStart{doing: true, again: true}
	return m.runEngine(engineMsg{again: true}, restartLine())
}

// loginVerb is the command that changes the page's start at login.
func (m *Model) loginVerb() string {
	if slices.ContainsFunc(m.page().Lines, func(l MacLine) bool { return l.Login && l.On }) {
		return names.EngineDisable
	}
	return names.EngineEnable
}

// changeLogin turns start at login the other way. It asks nothing: it starts
// and stops nothing now, and the row turns it back.
func (m *Model) changeLogin() tea.Cmd {
	line := names.Argv(m.loginVerb())
	m.engine = engineStart{doing: true, login: true}
	return m.runEngine(engineMsg{login: true}, line)
}

// restartWords is what the Restart row says: the command, where the app acts
// for nobody.
func (m *Model) restartWords() string {
	if m.hand == nil {
		return names.Tool + " " + names.EngineRestart
	}
	return "comes back by itself, in a few seconds"
}

// engineStartRows is the Engine's start on its page, and which of its rows is the one
// that starts it, sel where it is chosen, -1 where none is.
func (m *Model) engineStartRows(sel bool) (rows []widgets.PanelRow, at int) {
	rows = m.engineRows(true)
	at = slices.IndexFunc(rows, func(r widgets.PanelRow) bool { return r.Sel })
	if at >= 0 {
		rows[at].Sel = sel
	}
	if len(rows) > 0 {
		rows = append(rows, widgets.PanelRow{})
	}
	return rows, at
}

// actWords is what a row that acts says after its name, "" for one that opens
// a page.
func (m *Model) actWords(l MacLine) string {
	switch {
	case l.Stop:
		return m.stopWords()
	case l.Restart:
		return m.restartWords()
	}
	return ""
}

// startingRow is the Engine's start or restart under way.
func (m *Model) startingRow() widgets.PanelRow {
	if m.engine.login {
		return widgets.PanelRow{Text: "Changing start at login…"}
	}
	if m.engine.again {
		return widgets.PanelRow{Text: "Restarting the Engine…"}
	}
	return widgets.PanelRow{Text: "Starting the Engine…"}
}
