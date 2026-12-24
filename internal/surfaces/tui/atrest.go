package tui

// A fleet none of whose agents runs: what its overview says before its start,
// and who that start brings up.

import (
	"context"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Soon is what starting a fleet that is at rest does, as its own dry run
// plans it: who starts now, and which of them resume a conversation, who follows
// once a lead is ready, how many wait for room, and how many a note alone starts.
// AtLogin is whether the Engine that start brings up starts at login, nil where
// that was not read.
type Soon struct {
	Now         []string
	Resumes     []string
	AtLogin     *bool
	Then        []Behind
	Room, Later int
}

// A Behind is an agent that starts once its lead is ready.
type Behind struct{ Agent, Lead string }

// A SoonSource plans fleet's start, false where it could not.
type SoonSource func(ctx context.Context, fleet string) (Soon, bool)

// soonFor is how long the plan may take: it is a run of skein.
const soonFor = time.Minute

// soonRead is the plan of the fleet on show: asked for once while it rests.
type soonRead struct {
	fleet string
	soon  Soon
	ok    bool
}

// soonMsg is a plan read.
type soonMsg soonRead

// Planning is m saying who a start of this folder's fleet brings up, read
// through src under the context Reading gave.
func (m *Model) Planning(src SoonSource) *Model {
	m.soonSrc = src
	return m
}

// resting is whether f was read whole and nothing of it runs, waits or fell.
func (w World) resting(f Fleet) bool {
	return f.idle() && len(w.needsOf(f.Name)) == 0
}

// readSoon is the command that plans the start of the fleet on show, once each
// time it is opened at rest: nil for any other fleet than this folder's, whose
// overview is the one a person meets first.
func (m *Model) readSoon() tea.Cmd {
	f, ok := m.world.find(m.fleet)
	if m.screen != ScreenFleet || !ok || !f.Here || !m.world.resting(f) {
		m.soon = soonRead{}
		return nil
	}
	if m.soon.fleet == f.Name || m.soonSrc == nil || m.ctx == nil {
		return nil
	}
	m.soon = soonRead{fleet: f.Name}
	src, parent := m.soonSrc, m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, soonFor)
		defer cancel()
		s, ok := src(ctx, f.Name)
		return soonMsg{fleet: f.Name, soon: s, ok: ok}
	}
}

// heldNoteRows is the notes that wait for f's agents, the first few and how many
// more there are.
func (m *Model) heldNoteRows(f Fleet) []widgets.PanelRow {
	var rows []widgets.PanelRow
	for i, h := range f.Held {
		if i == listedShown && len(f.Held) > listedShown+1 {
			return append(rows, m.says(strconv.Itoa(len(f.Held)-i)+" more notes held: skein fleet show "+f.Name, true)...)
		}
		rows = append(rows, m.says(h, true)...)
	}
	return rows
}

// restingRows is what f's overview says of a fleet at rest: that nothing runs,
// who a start brings up where that is known, the notes that wait for its
// agents, and its folder where it is not this one.
func (m *Model) restingRows(f Fleet) []widgets.PanelRow {
	if ready := m.readyRows(f); ready != nil {
		return ready
	}
	none := "None of " + f.Name + "'s " + strconv.Itoa(f.Agents) + " agents is running."
	if f.Agents == 1 {
		none = f.Name + "'s one agent isn't running."
	}
	rows := m.says(none, false)
	if m.soon.ok && m.soon.fleet == f.Name {
		for _, l := range m.soon.soon.says(f.Agents) {
			rows = append(rows, m.says(l, false)...)
		}
	}
	rows = append(rows, m.heldNoteRows(f)...)
	if !f.Here && f.Dir != "" {
		rows = append(rows, widgets.PanelRow{Text: f.Dir, Dim: true, Says: true})
	}
	return rows
}

// says is s as sentences for a fleet of agents: none where a start brings up
// nobody.
func (s Soon) says(agents int) []string {
	var parts []string
	if len(s.Now) > 0 {
		parts = append(parts, some(s.Now)+" now")
	}
	for _, lead := range s.leads() {
		parts = append(parts, some(s.behind(lead))+" once "+lead+" is ready")
	}
	if len(parts) == 0 {
		return nil
	}
	line := "Start brings up " + strings.Join(parts, ", and ")
	if s.Room == 1 {
		line += "; 1 waits for room"
	} else if s.Room > 1 {
		line += "; " + strconv.Itoa(s.Room) + " wait for room"
	}
	out := []string{line + "."}
	who := strconv.Itoa(s.Later) + " more"
	if len(s.Now)+len(s.Then)+s.Room+s.Later == agents {
		who = "The other " + strconv.Itoa(s.Later)
	}
	switch {
	case s.Later == 1:
		out = append(out, strings.TrimSuffix(who, " 1")+" starts when its lead gives it work.")
	case s.Later > 1:
		out = append(out, who+" start when their lead gives them work.")
	}
	return out
}

// leads is each lead an agent of s waits for, in the order they come.
func (s Soon) leads() []string {
	var out []string
	seen := map[string]bool{}
	for _, b := range s.Then {
		if !seen[b.Lead] {
			seen[b.Lead] = true
			out = append(out, b.Lead)
		}
	}
	return out
}

// behind is who of s waits for lead.
func (s Soon) behind(lead string) []string {
	var out []string
	for _, b := range s.Then {
		if b.Lead == lead {
			out = append(out, b.Agent)
		}
	}
	return out
}

// listedShown is how many agents a sentence names before it counts the rest.
const listedShown = 3

// some is names as a sentence has them, past listedShown the first two and how
// many more.
func some(names []string) string {
	if len(names) > listedShown {
		names = []string{names[0], names[1], strconv.Itoa(len(names)-2) + " more"}
	}
	return listed(names)
}
