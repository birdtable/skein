package tui

// A pick is one row of Fleets that a person can select: a need, by its index
// in the world's needs, or a fleet, by its index in its fleets; the other is
// -1, and both are for the row that starts the Engine.
type pick struct{ need, fleet int }

// picks is Fleets' rows that select, in order: the Engine's start while it is
// down, what needs you, then the fleets.
func (m *Model) picks() []pick {
	out := make([]pick, 0, 1+len(m.world.Needs)+len(m.world.Fleets))
	if m.world.Engine == EngineDown {
		out = append(out, pick{need: -1, fleet: -1})
	}
	for i := range m.world.Needs {
		out = append(out, pick{need: i, fleet: -1})
	}
	for i := range m.world.Fleets {
		out = append(out, pick{need: -1, fleet: i})
	}
	return out
}

// keyOf is p by name, so a selection outlives a reading that moves it.
func (m *Model) keyOf(p pick) string {
	switch {
	case p.need >= 0:
		return m.world.Needs[p.need].key()
	case p.fleet >= 0:
		return "fleet " + m.world.Fleets[p.fleet].Name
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
	return m.engineRow() + len(m.world.needsOf(f.Name)) + len(shownActions(f))
}

// action is which of the overview's actions is selected, -1 for none.
func (m *Model) action() int {
	if at := m.act - m.engineRow() - len(m.world.needsOf(m.fleet)); at >= 0 && m.act < m.acts() {
		return at
	}
	return -1
}

// opens is the screen ↵ opens from the overview's selected row, and whether
// it opens one: a need opens none yet.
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
	if ns, at := m.world.needsOf(m.fleet), m.act-m.engineRow(); at >= 0 && at < len(ns) {
		return ns[at].key()
	}
	return ""
}
