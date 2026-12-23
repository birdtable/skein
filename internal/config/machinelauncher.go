package config

import "github.com/birdtable/skein/internal/formation"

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
	own := Source{File: t.rosterShow(), Line: formation.LineOf(t.project.lines, keyLauncher)}.String()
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
	src := Source{Level: Machine.String(), File: "machine.toml"}
	if t.machine != nil {
		src.Line = formation.LineOf(t.machine.lines, "launcher.kind")
	}
	return src, true
}
