package tui

// A pick is one row of Fleets that a person can select: a need, by its index
// in the world's needs, or a fleet, by its index in its fleets; the other is
// -1, and both are for the row that starts the Engine and, where makes is set,
// the one that makes a new fleet, or adds the one a folder has already.
type pick struct {
	need, fleet int
	makes, adds bool
	at          string // the row of Something else it is, "" for any other
}

// picks is Fleets' rows that select, in order: the Engine's start while it is
// down, what needs you, the fleets, the new fleet, the one to add, and what else
// there is.
func (m *Model) picks() []pick {
	out := make([]pick, 0, 1+len(m.world.Needs)+len(m.world.Fleets))
	if m.engineRow() == 1 {
		out = append(out, pick{need: -1, fleet: -1})
	}
	for i := range m.world.Needs {
		out = append(out, pick{need: i, fleet: -1})
	}
	for i := range m.world.Fleets {
		out = append(out, pick{need: -1, fleet: i})
	}
	if m.offersNew() {
		out = append(out, pick{need: -1, fleet: -1, makes: true})
	}
	if m.offersAdd() {
		out = append(out, pick{need: -1, fleet: -1, adds: true})
	}
	for _, r := range m.elseRows() {
		out = append(out, pick{need: -1, fleet: -1, at: r.name})
	}
	return out
}

// offersNew is whether Fleets has the rows that make a new fleet and add one: under the
// fleets it lists, or where it has read that there are none.
func (m *Model) offersNew() bool {
	return m.maker != nil && m.world.Unread == "" && (len(m.world.Fleets) > 0 || m.world.Counted || m.src == nil)
}

// offersAdd is whether Fleets has the row that adds a fleet whose skein.toml is
// there already: where it lists none.
func (m *Model) offersAdd() bool { return m.offersNew() && len(m.world.Fleets) == 0 }

// onNew is whether that row is selected.
func (m *Model) onNew() bool {
	ps := m.picks()
	return m.screen == ScreenFleets && m.sel < len(ps) && ps[m.sel].makes
}

// onAdd is whether the row that adds a fleet is selected.
func (m *Model) onAdd() bool {
	ps := m.picks()
	return m.screen == ScreenFleets && m.sel < len(ps) && ps[m.sel].adds
}

// keyOf is p by name, so a selection outlives a reading that moves it.
func (m *Model) keyOf(p pick) string {
	switch {
	case p.need >= 0:
		return m.world.Needs[p.need].key()
	case p.fleet >= 0:
		return "fleet " + m.world.Fleets[p.fleet].Name
	case p.makes:
		return "new"
	case p.adds:
		return "add"
	case p.at != "":
		return "else " + p.at
	}
	return "engine"
}

// key is n by name and reason, so two needs of one agent are two rows.
func (n Need) key() string { return "need " + n.who(false) + " " + n.Reason }

// selKey is the selected row by name, "" for none.
func (m *Model) selKey() string {
	if ps := m.picks(); m.sel < len(ps) {
		return m.keyOf(ps[m.sel])
	}
	return ""
}

// selected is the fleet the selection is on, if any.
// A need's fleet is the fleet it names.
func (m *Model) selected() (Fleet, bool) {
	ps := m.picks()
	if m.screen != ScreenFleets || m.sel >= len(ps) {
		return Fleet{}, false
	}
	switch p := ps[m.sel]; {
	case p.need >= 0:
		return m.world.find(m.world.Needs[p.need].Fleet)
	case p.fleet >= 0:
		return m.world.Fleets[p.fleet], true
	}
	return Fleet{}, false
}

// acts is how many rows of the overview on show select: the Engine's start
// while it is down, its needs and its actions.
func (m *Model) acts() int {
	f, ok := m.world.find(m.fleet)
	if !ok {
		return 0
	}
	return m.topRow() + len(m.world.needsOf(f.Name)) + len(shownActions(f))
}

// action is which of the overview's actions is selected, -1 for none.
func (m *Model) action() int {
	if at := m.act - m.topRow() - len(m.world.needsOf(m.fleet)); at >= 0 && m.act < m.acts() {
		return at
	}
	return -1
}

// opens is the screen ↵ opens from the overview's selected row, and whether
// it opens one: a need has a verb of its own (needVerb).
func (m *Model) opens() (Screen, bool) {
	f, ok := m.world.find(m.fleet)
	at := m.action()
	if m.screen != ScreenFleet || !ok || at < 0 {
		return ScreenFleets, false
	}
	return shownActions(f)[at].opens, true
}

// needKey is the need selected on the overview by name, "" for none.
func (m *Model) needKey() string {
	if ns, at := m.world.needsOf(m.fleet), m.act-m.topRow(); at >= 0 && at < len(ns) {
		return ns[at].key()
	}
	return ""
}
