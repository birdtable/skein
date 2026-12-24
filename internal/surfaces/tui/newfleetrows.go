package tui

// What the first three new-fleet screens show: where the fleet lives, who is on
// it to begin with, and what setting it up will write.

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// changeHint stands after the field e changes.
const changeHint = "   e to change"

// whereRows is the folder and the name, what the folder is, and what this
// computer has. Where no fleet can live there it says why instead.
func (m *Model) whereRows() []widgets.PanelRow {
	n := &m.nf
	before, after := []rune(nil), []rune(nil)
	if n.typing {
		before, after = n.halves()
	}
	value := func(f nfField, kept, side string) string {
		switch {
		case n.typing && n.field == f:
			return string(before) + "▏" + string(after)
		case n.field == f:
			return kept + changeHint
		case side != "":
			return padTo(kept, nameWidth) + side
		}
		return kept
	}
	dir := n.at.dir
	if dir == "" { // refused, so as it was typed
		dir = n.dir
	}
	from := "from the folder"
	if n.name != "" {
		from = "as you typed it"
	}
	rows := []widgets.PanelRow{{Text: "Where does it live?", Head: true}, {}}
	rows = append(rows, m.labelled("Folder", value(fieldFolder, dir, ""), false)...)
	switch {
	case n.typing && strings.TrimSpace(n.draft) == "" && n.field == fieldFolder:
		return append(rows, m.labelled("", "Type a folder, or press esc to leave it as it was.", true)...)
	case n.typing && n.field == fieldFolder:
		return append(rows, m.labelled("", "A folder that is there already.", true)...)
	}
	repo := n.repo
	if repo == "" {
		repo = "reading it…"
	}
	if n.bad != "" && n.name == "" {
		return append(append(rows, widgets.PanelRow{}), m.wrap(sentence(n.bad), false)...)
	}
	rows = append(append(rows, m.labelled("", repo, true)...), widgets.PanelRow{})
	rows = append(rows, m.labelled("Name", value(fieldName, n.shownName(), from), false)...)
	rows = append(rows, widgets.PanelRow{})
	if n.bad != "" { // the name typed is what is wrong
		return append(rows, m.wrap(sentence(n.bad), false)...)
	}
	tools := n.tools
	if tools == "" {
		tools = "looking for claude and a launcher…"
	}
	rows = append(append(rows, m.wrap(tools, true)...), widgets.PanelRow{})
	return append(rows, m.wrap("skein.toml goes at the folder's top, beside the code it works on.", false)...)
}

// The columns of the first screen: its labels, and the name before where it is
// from.
const (
	labelWidth = 9
	nameWidth  = 42
)

// labelled is text behind label, over as many rows as it takes, each under the
// first.
func (m *Model) labelled(label, text string, dim bool) []widgets.PanelRow {
	var rows []widgets.PanelRow
	for l := range strings.SplitSeq(ansi.Wrap(text, max(m.width-6-labelWidth, 1), " /"), "\n") {
		rows = append(rows, widgets.PanelRow{Text: padTo(label, labelWidth) + l, Dim: dim})
		label = ""
	}
	return rows
}

// whoRows is who the fleet may begin with, each with what it is for.
func (m *Model) whoRows() []widgets.PanelRow {
	if m.nf.copies {
		return m.copyRows()
	}
	rows := []widgets.PanelRow{{Text: "Who's on it to begin with?", Head: true}, {}}
	setups, width := m.maker.Setups(), 0
	for _, s := range setups {
		width = max(width, ansi.StringWidth(s.Text))
	}
	for i, s := range setups {
		rows = append(rows, widgets.PanelRow{Text: padTo(s.Text, width) + "   " + s.Note, Sel: i == m.nf.setup})
	}
	return append(append(rows, widgets.PanelRow{}), m.wrap("Add agents any time: Agents › Add, or skein agent add.", true)...)
}

// otherAt are the fleets here whose setup can be copied, and which is lit: the
// one last moved to, by name, since a new reading can put others before it.
func (m *Model) otherAt() (int, []Fleet) {
	var out []Fleet
	at := 0
	for _, f := range m.world.Fleets {
		if f.File == "" { // it did not open
			continue
		}
		if f.Name == m.nf.other {
			at = len(out)
		}
		out = append(out, f)
	}
	return at, out
}

// moveOther moves the light among the fleets to copy.
func (m *Model) moveOther(a keys.Action) {
	if at, others := m.otherAt(); len(others) > 0 {
		m.nf.other = others[keys.Selection{Row: at}.Move(a, len(others), 1).Row].Name
	}
}

// copyRows is the fleets here to copy the setup of. None where skein's list was
// not read is said as that (R5).
func (m *Model) copyRows() []widgets.PanelRow {
	rows := []widgets.PanelRow{{Text: "Whose setup?", Head: true}, {}}
	at, others := m.otherAt()
	switch {
	case m.world.Unread != "":
		return append(rows, m.wrap("The fleets here could not be read: "+sentence(m.world.Unread), false)...)
	case len(others) == 0:
		return append(rows, m.wrap("There's no other fleet here to copy.", false)...)
	}
	width := 0
	for _, f := range others {
		width = max(width, ansi.StringWidth(f.Name))
	}
	for i, f := range others {
		rows = append(rows, widgets.PanelRow{Text: padTo(f.Name, width) + "    " + f.Dir, Sel: i == at})
	}
	return append(append(rows, widgets.PanelRow{}), m.wrap("Its kinds and teams come with it. Its agents get new names, and work in this folder's repo.", true)...)
}

// writesRows is what setting the fleet up will write, and whether to.
func (m *Model) writesRows() []widgets.PanelRow {
	n := &m.nf
	rows := []widgets.PanelRow{{Text: "What setting up " + n.at.name + " will write", Head: true}, {}}
	switch {
	case n.no != "":
		return append(rows, m.wrap("Nothing: "+strings.TrimSuffix(n.no, ".")+".", false)...)
	case len(n.plan) == 0:
		return append(rows, widgets.PanelRow{Text: "working it out…", Dim: true})
	}
	width := 0
	for _, l := range n.plan {
		width = max(width, ansi.StringWidth(l.Name))
	}
	for _, l := range n.plan {
		rows = append(rows, widgets.PanelRow{Text: padTo(l.Name, width) + "    " + l.What})
	}
	return append(append(rows, widgets.PanelRow{},
		widgets.PanelRow{Text: "Set it up", Sel: n.choice == choiceSet},
		widgets.PanelRow{Text: "Back", Sel: n.choice == choiceBack},
		widgets.PanelRow{}), m.wrap("Nothing is written until you set it up.", true)...)
}
