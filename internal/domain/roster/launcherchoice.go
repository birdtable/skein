package roster

import "slices"

// A LauncherChoice is the launcher a project's agents run on here, and the
// file and line that named it.
type LauncherChoice struct {
	Name string `json:"name"`
	From string `json:"from"`
	// Over is the roster's launcher where machine.toml's is over it, and
	// OverFrom its line.
	Over     string `json:"over,omitempty"`
	OverFrom string `json:"overFrom,omitempty"`
	// Also are the other launchers a kind or an agent names.
	Also []string `json:"also,omitempty"`
}

// LauncherChoice is t's.
func (t *Tree) LauncherChoice() LauncherChoice {
	f := t.Formation
	own := Source{File: t.rosterShow(), Line: LineOf(t.project.Lines, KeyLauncher)}.String()
	c := LauncherChoice{Name: f.Launcher, From: own, Also: t.Launchers().Names[1:]}
	if src, ok := t.machineLauncher(); ok {
		c.From, c.Over, c.OverFrom = src.String(), f.RosterLauncher, own
	}
	return c
}

// machineLauncher is where machine.toml names this machine's launcher, over
// every level of the roster's, and false where it names none.
func (t *Tree) machineLauncher() (Source, bool) {
	if t.Formation.RosterLauncher == "" {
		return Source{}, false
	}
	src := Source{Level: LevelMachine.String(), File: "machine.toml"}
	if t.machine != nil {
		src.Line = LineOf(t.machine.Lines, "launcher.kind")
	}
	return src, true
}

// LauncherNames is which launcher each agent and each kind's instances name,
// and every name, the project's first. Read only.
type LauncherNames struct {
	Agents, Kinds map[string]string
	Names         []string
}

// Launchers is t's, resolved once for a loaded tree: each command makes its
// own launchers from it, since a launcher may keep what one command read. A
// Tree made by hand resolves it each time.
func (t *Tree) Launchers() LauncherNames {
	if t.launchers == nil {
		return t.pickLaunchers()
	}
	return t.launchers()
}

// pickLaunchers resolves every agent and kind of t for its launcher. An
// agent and a kind may share a name: an agent's is its own, and a kind's is
// its instances'.
func (t *Tree) pickLaunchers() LauncherNames {
	f := t.Formation
	l := LauncherNames{Agents: map[string]string{}, Kinds: map[string]string{}, Names: []string{f.Launcher}}
	for _, set := range []struct {
		names []string
		into  map[string]string
	}{{t.Agents(), l.Agents}, {t.Kinds(), l.Kinds}} {
		for _, n := range set.names {
			e, err := t.Resolve(n)
			if err != nil {
				continue
			}
			name := e.LauncherOr(f.Launcher)
			set.into[n] = name
			if !slices.Contains(l.Names, name) {
				l.Names = append(l.Names, name)
			}
		}
	}
	return l
}
