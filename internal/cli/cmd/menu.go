package cmd

// What `skein` on its own does at a terminal: offers the commands, in the
// order a person meets them, and runs the one picked. A command that names an agent asks which, from the roster, and
// send asks for its note, so no row needs a second line typed. Off a
// terminal, or in an agent's session, the root prints the help instead: a
// pipe or an agent waiting on a keypress is a hang.

import (
	"os"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// entry is one row. The blurb says when you would want it.
type entry struct {
	name  string
	blurb string
	// endsGroup puts a blank line under this row.
	endsGroup bool
	// more is offered under the more row, not on the first menu.
	more bool
	// agent is a command that names one agent, asked for after the pick.
	agent bool
}

// The values of the rows that are not commands. Not entries, because
// entries are commands and a test holds them against the command tree.
const (
	moreRow  = "\x00more"
	leaveRow = "\x00leave"
)

var entries = []entry{
	{name: names.Status, blurb: "every agent and its state"},
	{name: names.Plan, blurb: "the roster against what runs, and what up would do"},
	{name: names.Up, blurb: "start what is missing or crashed, inside the checks on a start", endsGroup: true},

	{name: names.Start, blurb: "one agent", agent: true},
	{name: names.Stop, blurb: "stand one agent down, refusing unsaved work", agent: true},
	{name: names.Park, blurb: "close an agent idle at its prompt, to resume it later", agent: true},
	{name: names.Open, blurb: "the line that opens an agent's session", agent: true},
	{name: names.Send, blurb: "a note to an agent, waking it if it sleeps", agent: true, endsGroup: true},

	{name: names.Report, blurb: "what needs you, what was proven, and the night's failures"},
	{name: names.Doctor, blurb: "what this machine gives skein, and what it is missing"},

	{name: names.Init, blurb: "a starter skein.toml and run log for a new project", more: true},
	{name: names.Setup, blurb: "the plugin, the login agent, and the clones and worktrees to type", more: true},
	{name: names.Check, blurb: "the roster and every config file beside it", more: true},
	{name: names.Release, blurb: "deliver the notes held for an agent", agent: true, more: true},
	{name: names.Version, blurb: "what this build is", more: true},
}

// MenuNames is what the menu offers, on its first page and under more, so a
// test can keep it in step with the command tree.
func MenuNames() []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.name)
	}
	return out
}

// CanAsk is whether a person can be asked here: a terminal on both streams,
// and not an agent's session, which runs skein through its own tools with
// nobody at the keys, nor a run told to ask nothing (--no-input). Every
// question skein asks waits on it.
func CanAsk() bool { return con.CanAsk() && !ui.Run.NoInput && os.Getenv("SKEIN_AGENT") == "" } //nolint:forbidigo // SKEIN_AGENT, read here as before the move to go-console, which moved only the session

// Menu offers the commands and returns the argv for the one picked, the
// agent and the note asked for where it takes them. file is the roster the
// agents are offered from. Returns false when there is nobody to ask, or
// they chose nothing.
func Menu(file string) ([]string, bool) {
	if !CanAsk() {
		return nil, false
	}
	picked, ok := con.Pick("What would you like to do?", menuChoices(false), "<command>")
	if ok && picked == moreRow {
		picked, ok = con.Pick("Every command", menuChoices(true), "<command>")
	}
	if !ok || picked == leaveRow || picked == moreRow {
		return nil, false
	}
	argv := []string{picked}
	for _, e := range entries {
		if e.name != picked || !e.agent {
			continue
		}
		name, ok := pickAgent(file)
		if !ok {
			return nil, false
		}
		argv = append(argv, name)
		if picked == names.Send {
			note, ok := con.AskForText("The note", "what "+name+" reads at its next turn", "", nil)
			if !ok {
				return nil, false
			}
			argv = append(argv, note)
		}
	}
	return argv, true
}

// pickAgent offers the roster's agents, or asks for a name where the roster
// can't be read: the command it runs says what is wrong with it.
func pickAgent(file string) (string, bool) {
	f, err := formation.Load(paths.Dirs{}, file) // the agents' names alone: no clone is placed
	if err != nil || len(f.Agents) == 0 {
		return con.AskForText("Which agent?", "its name in "+file, "", nil)
	}
	choices := make([]look.Choice, 0, len(f.Agents))
	for _, a := range f.Agents {
		choices = append(choices, look.Choice{Label: a.Name, Blurb: a.Role, Value: a.Name})
	}
	return con.Pick("Which agent?", choices, "<agent>")
}

// menuChoices is the first menu, or with every the whole list.
func menuChoices(every bool) []look.Choice {
	choices := make([]look.Choice, 0, len(entries)+2)
	for _, e := range entries {
		if e.more && !every {
			continue
		}
		choices = append(choices, look.Choice{Label: e.name, Blurb: e.blurb, Value: e.name, Gap: e.endsGroup})
	}
	if !every {
		choices = append(choices, look.Choice{Label: "more", Blurb: "init, setup, check, release, version", Value: moreRow, Gap: true})
	} else {
		choices[len(choices)-1].Gap = true
	}
	return append(choices, look.Choice{Label: "quit", Blurb: "leave without running anything", Value: leaveRow})
}
