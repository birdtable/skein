package cmd

import (
	"errors"
	"fmt"
	"os"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ProjectFile is the skein.toml --project names through the registry (one
// project, or the one the folder is in), or file when project is "". An
// unregistered project is usage, and an unreadable registry failed, each said.
func ProjectFile(d paths.Dirs, project, file string) (string, int) {
	if project == "" {
		return file, 0
	}
	s, err := registry.Resolve(registry.Ask{Project: project, Dirs: d})
	switch {
	case errors.Is(err, registry.ErrUnknownProject):
		return "", ending.As(ending.Usage, ui.End(ui.Refused(err.Error()+". skein projects lists the projects that are")))
	case err != nil:
		return "", ending.As(ending.Failed, ui.Die("could not read the project registry: %v", err))
	}
	return s.File, 0
}

// RosterAsk is what a command was told about which roster it means.
type RosterAsk struct {
	File    string // --file, or its default, skein.toml
	FileSet bool   // --file was given
	Project string // --fleet, or --project
	Pick    bool   // a command that needs the roster is about to run: ask on a terminal
}

// ResolveRoster is the skein.toml a command runs on, first match wins
// (#184): --file, --fleet or --project, SKEIN_FILE, SKEIN_FLEET,
// SKEIN_PROJECT, the folder's
// skein.toml, the one project the registry holds. None of them is a file
// the load then says is missing, with the lines that would have named one.
// The registry is read once.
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
	entries, err := registry.Read(d)
	if err != nil {
		entries = nil
	}
	for _, v := range fleetVars() {
		if e, ok := registry.Find(entries, v.value); ok {
			return e.File, 0
		}
	}
	if _, err := os.Stat(a.File); err == nil {
		return a.File, 0
	}
	if len(entries) > 1 && a.Pick && CanAsk() {
		return pickProject(entries, a.File), 0
	}
	if len(entries) != 1 {
		return a.File, 0
	}
	fmt.Fprintf(os.Stderr, "project %s, the only one registered\n", entries[0].Name)
	return entries[0].File, 0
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

// pickProject offers the registered projects on a terminal and returns the
// roster of the one chosen. Backing out, or no terminal, is the file asked
// for, which the load then says is missing with the lines that name a
// project: a command never prompts without someone to answer.
func pickProject(entries []registry.Entry, file string) string {
	choices := make([]look.Choice, 0, len(entries))
	for _, e := range entries {
		choices = append(choices, look.Choice{Label: e.Name, Blurb: e.File, Value: e.File})
	}
	if f, ok := con.Pick("Which project?", choices, "--file"); ok {
		return f
	}
	return file
}
