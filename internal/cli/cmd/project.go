package cmd

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ProjectFile is the skein.toml --fleet names through the registry (one
// project, or the one the folder is in), or file when project is "". An
// unregistered project is usage, and an unreadable registry failed, each said.
func ProjectFile(d paths.Dirs, project, file string) (string, int) {
	if project == "" {
		return file, 0
	}
	s, err := projectscope.Resolve(projectscope.Ask{Project: project, Dirs: d})
	switch {
	case errors.Is(err, projectscope.ErrUnknownProject):
		return "", ending.As(ending.Usage, ui.End(ui.Refused(err.Error()+". "+names.Tool+" "+names.Fleets+" lists the fleets that are")))
	case err != nil:
		return "", unreadRegistry("--fleet "+project, err)
	}
	return s.File, 0
}

// unreadRegistry ends a command whose fleet asked names, where err kept the
// registry from being read: which skein.toml it means is not known, and no
// other is taken for it.
func unreadRegistry(asked string, err error) int {
	hint := "--file names a skein.toml without it"
	if errors.Is(err, spec.ErrEngineDown) {
		hint = names.Tool + " " + names.EngineStart + " starts the Engine, which holds it; " + hint
	}
	return ending.As(ending.Failed, ui.Die("could not read the list of fleets, so %s was not looked up and nothing ran: %v\n%s", asked, err, hint))
}

// isFleets is whether file is the skein.toml of the project called name.
func isFleets(d paths.Dirs, file, name string) bool {
	f, err := rostertree.LoadRoster(d, file)
	return err == nil && f.Project == name
}

// RosterAsk is what a command was told about which roster it means.
type RosterAsk struct {
	File    string // --file, or its default, skein.toml
	FileSet bool   // --file was given
	Project string // --fleet
	Pick    bool   // a command that needs the roster is about to run: ask on a terminal
	Spare   bool   // the command runs on no roster: an unread registry doesn't stop it
	Names   string // the agent or kind the command names, "" for none: where the fleet has none so called, no count line
	Starts  string // the agent the command starts, for the count line; "" for none
	Counts  bool   // the command's own first line names the fleet and counts it: no count line
}

// ResolveRoster is the skein.toml a command runs on, first match wins
// (#184): --file, --fleet, SKEIN_FILE, SKEIN_FLEET,
// SKEIN_PROJECT, the folder's skein.toml or the first in the folders above it
// (RosterHere), the one project the registry holds. None of them is a file
// the load then says is missing, with the lines that would have named one.
// The registry is read once. Where it can't be, a SKEIN_FLEET or, with none,
// a SKEIN_PROJECT that is not the folder's own fleet ends the command.
func ResolveRoster(d paths.Dirs, a RosterAsk) (string, int) {
	switch {
	case a.FileSet:
		return a.File, 0
	case a.Project != "":
		return ProjectFile(d, a.Project, a.File)
	}
	if f := os.Getenv("SKEIN_FILE"); f != "" {
		return f, 0
	}
	here := RosterHere(d, a.File)
	entries, err := registry.Read(d)
	if err != nil {
		if v := fleetVarSet(); v.value != "" && !a.Spare && !isFleets(d, cmp.Or(here, a.File), v.value) {
			return "", unreadRegistry(v.name+"="+v.value, err)
		}
		entries = nil
	}
	for _, v := range fleetVars() {
		if e, ok := registry.Find(entries, v.value); ok {
			return e.File, 0
		}
	}
	if here != "" {
		if here != a.File && !a.Spare {
			ui.Aside("no " + roster.FileName + " in this folder: using " + here)
		}
		return here, 0
	}
	if len(entries) > 1 && a.Pick && CanAsk() {
		return pickProject(entries, a.File), 0
	}
	if len(entries) != 1 {
		return a.File, 0
	}
	ui.Aside("fleet " + entries[0].Name + ", the only one registered")
	return entries[0].File, 0
}

// RosterHere is the skein.toml of the folder a command runs in: file, the
// folder's own, or else the first in the folders above, by its full path, as
// git finds a repo from inside it (projectscope.WalkUp, which stops at the home
// folder). It is "" where there is none. One in the folder that can't be read
// is still the folder's, so the load says so and no other fleet is taken.
func RosterHere(d paths.Dirs, file string) string {
	if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
		return file
	}
	cwd, err := os.Getwd()
	if err != nil || file != roster.FileName {
		return ""
	}
	return projectscope.WalkUp(filepath.Dir(cwd), d.Home)
}

// A fleetVar is a variable that names a fleet, and what it is set to.
type fleetVar struct{ name, value string }

// fleetVars are the variables that name the fleet a command runs on, set or
// not, the one that wins first: SKEIN_FLEET, a person's, then SKEIN_PROJECT,
// which skein sets in every session it starts.
func fleetVars() []fleetVar {
	return []fleetVar{
		{"SKEIN_FLEET", os.Getenv("SKEIN_FLEET")},     //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
		{"SKEIN_PROJECT", os.Getenv("SKEIN_PROJECT")}, //nolint:forbidigo // as above
	}
}

// fleetVarSet is the variable of fleetVars that is set and wins, with no
// value where none is.
func fleetVarSet() fleetVar {
	for _, v := range fleetVars() {
		if v.value != "" {
			return v
		}
	}
	return fleetVar{}
}

// RosterFromVariable is whether a variable names the roster a command runs on,
// ahead of this folder's.
func RosterFromVariable() bool {
	return os.Getenv("SKEIN_FILE") != "" || fleetVarSet().value != "" //nolint:forbidigo // cli.config.3: nothing hands the surface its environment
}

// pickProject offers the registered projects on a terminal and returns the
// roster of the one chosen. Backing out, or no terminal, is the file asked
// for, which the load then says is missing with the lines that name a
// project: a command never prompts without someone to answer.
func pickProject(entries []registry.Entry, file string) string {
	choices := make([]look.Choice, 0, len(entries))
	for _, e := range entries {
		choices = append(choices, look.Choice{Label: e.Name, Blurb: e.File, Value: e.File})
	}
	if f, ok := con.Pick("Which fleet?", choices, "--file"); ok {
		return f
	}
	return file
}
