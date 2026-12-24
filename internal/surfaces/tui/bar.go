package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// panelFoot is the typed command where the key bar has no room for it, for the
// panel's bottom edge: "" where the bar shows it or one of rows says it already.
func (m *Model) panelFoot(rows []widgets.PanelRow) string {
	typed := m.typed()
	if typed == "" || (m.err == "" && widgets.BarHolds(m.look, m.barKeys(), typed, m.width)) {
		return ""
	}
	for _, r := range rows {
		if strings.Contains(r.Text, typed) {
			return ""
		}
	}
	return typed
}

// typed is the command a person types for what the selection is on: the
// fleet's status, an agent's start, this computer's checks, or the fleets
// skein knows.
func (m *Model) typed() string {
	switch {
	case m.help:
		return "" // the help is no screen of its own
	case m.finding:
		return m.findTyped()
	case m.screen == ScreenNewFleet:
		return m.newFleetTyped()
	case m.follows():
		return m.fleetTyped(names.Up)
	case m.onEngine() && m.screen == ScreenFleet && m.topRow() == 1 && m.engineRow() == 0:
		return m.fleetTyped(names.Up)
	case m.onEngine():
		return asTyped(m.topLine())
	case m.reads():
		return m.readTyped()
	case m.screen == ScreenStop && m.stopRows() > 1:
		return asTyped(stopLine(m.stop.n))
	case m.screen == ScreenStop:
		return "" // the screen says it, where a narrow bar would drop it
	case m.screen == ScreenMac && m.page() != nil:
		return m.page().Typed
	case m.screen == ScreenCommands:
		return "skein help"
	case m.screen == ScreenFleets:
		return "skein " + names.Fleet // it prints what the screen lists
	case m.screen == ScreenMac:
		return "skein doctor"
	case m.screen == ScreenStarting:
		return m.runTyped()
	case m.screen == ScreenStart && m.picked() != "":
		return m.startTyped()
	case m.screen == ScreenAgents:
		return "skein agent --fleet " + m.fleet
	case m.screen == ScreenAgent:
		return m.agentTyped()
	case m.typedOnEnd() != "":
		return m.typedOnEnd()
	case m.needByHand() != "":
		return m.needByHand()
	}
	return m.fleetTyped(names.Overview)
}

// startTyped is the command that starts the agent picked.
func (m *Model) startTyped() string {
	if m.hand != nil {
		return asTyped(m.lineOf(names.Start, m.picked()))
	}
	// in the fleet's own folder skein start names that fleet already
	if f, ok := m.world.find(m.fleet); ok && f.Here {
		return "skein agent start " + m.picked()
	}
	return "skein agent start " + m.picked() + " --fleet " + m.fleet
}

// needByHand is the command that answers the overview's selected need where ↵
// can't: an app that only shows, in an agent's session or a dry run.
func (m *Model) needByHand() string {
	n, ok := m.needAt()
	if verb := m.verbOf(n); !ok || m.needVerb() != "" || verb != VerbAnswer && verb != VerbTalk {
		return ""
	}
	return asTyped(m.lineIn(n.Fleet, names.Open, n.Agent))
}

// fleetTyped is command on the fleet on show, as a person types it: by its name,
// but in its own folder, where skein takes that fleet by itself.
func (m *Model) fleetTyped(command string) string {
	line := names.Tool + " " + command
	if f, ok := m.world.find(m.fleet); !ok || !f.Here {
		line += " " + m.fleet
	}
	return line
}

// runsRow is the exact commands ↵ runs, whole, whatever the key bar has room
// for.
func (m *Model) runsRow(lines ...[]string) []widgets.PanelRow {
	if len(lines) == 0 {
		return nil
	}
	return append([]widgets.PanelRow{{}}, m.typedRows(lines...)...)
}

// typedRows are lines as a person types them, on one row where they fit and a
// row each where they don't. A long one goes on at a space, never at a
// hyphen, which would part a flag from its dashes.
func (m *Model) typedRows(lines ...[]string) []widgets.PanelRow {
	const joined = "\u2011" // a hyphen no wrap breaks at, and as wide as one
	text := "$ " + asTyped(lines...)
	if ansi.StringWidth(text) > m.width-6 {
		text = strings.ReplaceAll(text, " && ", " &&\n")
	}
	rows := m.wrap(strings.ReplaceAll(text, "-", joined), true)
	for i := range rows {
		rows[i].Text = strings.ReplaceAll(rows[i].Text, joined, "-")
	}
	return rows
}

// startKeys is the Start screen's keys: any letter filters, so no other key
// works there.
func (m *Model) startKeys() []widgets.Key {
	esc := wordBack
	if m.filter != "" {
		esc = "clear"
	}
	out := []widgets.Key{{Words: "type to filter"}}
	if m.filter == "" {
		out = append(out, widgets.Key{Cap: "↑↓", Words: wordMove})
	}
	if m.canAct() {
		out = append(out, widgets.Key{Cap: "↵", Words: wordStart})
	}
	return append(out, widgets.Key{Cap: capEsc, Words: esc})
}

// barKeys is the key bar's keys for the screen on show: only keys that work
// there, the screen's own first, then quit and help.
func (m *Model) barKeys() []widgets.Key {
	var out []widgets.Key
	find := widgets.Key{Cap: "/", Words: "find"}
	switch {
	case m.help:
		out = append(out, widgets.Key{Cap: capEsc, Words: "close help"})
	case m.finding:
		return append(out, widgets.Key{Cap: "↵", Words: wordOpen}, widgets.Key{Cap: capEsc, Words: wordBack})
	case m.screen == ScreenStart:
		return m.startKeys()
	case m.screen == ScreenStarting:
		out = append(out, m.runKeys()...)
	case m.screen == ScreenNewFleet:
		return m.newFleetKeys() // q and ? are letters where a field is edited, and help lists them
	case m.screen == ScreenMac:
		out = append(out, m.macKeys()...)
	case m.screen == ScreenCommands:
		out = append(out, widgets.Key{Cap: capEsc, Words: wordFleets}, widgets.Key{Cap: "↑↓", Words: wordMove})
	case m.screen == ScreenStop:
		out = append(out, m.stopKeys()...)
		if m.stop.typing {
			return out // q and ? are text
		}
	case m.screen == ScreenAgents:
		out = append(append(out, m.treeKeys()...), find)
	case m.screen == ScreenAgent && m.one.typing:
		return m.agentKeys() // q and ? are letters of the note
	case m.screen == ScreenAgent:
		out = append(out, m.agentKeys()...)
	case m.reads():
		out = append(out, widgets.Key{Cap: capEsc, Words: wordBack}, widgets.Key{Cap: "↑↓", Words: wordMove})
		if verb := m.settingVerb(); m.screen == ScreenSettings && verb != "" {
			out = append(out, widgets.Key{Cap: "↵", Words: verb})
		}
	case m.follows(), m.startBroke(), m.stops():
		out = append(out, m.fleetKeys()...)
	case m.screen == ScreenFleet:
		out = append(append(out, m.fleetKeys()...), find)
	default:
		out = append(out, m.fleetsKeys(find)...)
	}
	for _, b := range keys.For(keys.All) {
		if b.Foot && (!m.help || b.Action != keys.ToggleHelp) { // esc closes the help
			out = append(out, widgets.Key{Cap: b.Keys[0], Words: b.Help, Least: m.screen == ScreenFleet}) // the tabs' keys are worth more there
		}
	}
	return out
}
