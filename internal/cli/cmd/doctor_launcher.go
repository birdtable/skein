package cmd

import (
	"strings"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// rosterLauncher is the launcher the agents of the roster at file run on
// here, and which file named it: nil with no roster that loads.
func rosterLauncher(d paths.Dirs, file string) *roster.LauncherChoice {
	t := loadedRoster(d, file)
	if t == nil {
		return nil
	}
	c := t.LauncherChoice()
	return &c
}

// printLauncher is the line that says which launcher is used, where it came
// from and the roster's own where machine.toml's is over it.
func printLauncher(c *roster.LauncherChoice) {
	if c == nil {
		return
	}
	line := "from " + c.From
	if c.Over != "" {
		line += ", over " + c.Over + " in " + c.OverFrom
	}
	if len(c.Also) > 0 {
		line += "; a kind or an agent names " + strings.Join(c.Also, ", ")
	}
	con.Log("%s %s, %s", con.Column("launcher", 14), c.Name, con.Note(line))
}
