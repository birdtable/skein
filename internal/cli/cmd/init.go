package cmd

// init, a starter skein.toml and run log for a simple project.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// InitOptions are init's flags.
type InitOptions = initfleet.Options

// InitPin is the version init pins where --pin is not given.
const InitPin = initfleet.DefaultPin

// Init writes skein.toml and docs/runs/<date>.md, under the rule that nothing
// changes without --apply: a dry run says what it would write. It refuses to
// write over a skein.toml that is there.
func Init(o InitOptions) int {
	p, err := initfleet.Make(o)
	if fail, ok := errors.AsType[*initfleet.Failure](err); ok {
		switch fail.Kind {
		case initfleet.FailDir:
			return ui.Die("could not tell which folder this is: %v", fail.Cause)
		case initfleet.FailExists:
			return ui.End(ui.Refused(ui.Name(fail.Path) + " is there already, and init writes only a new one"))
		case initfleet.FailRead:
			return ui.Die("could not read %s: %v", ui.Name(fail.Path), fail.Cause)
		case initfleet.FailTeam:
			return ending.As(ending.Usage, ui.Die("--agents %d: a team here is 1 to %d agents, a lead and the rest under it", fail.Team, formation.MaxTeam))
		case initfleet.FailCheck:
			return ending.As(ending.Usage, ui.Die("init writes no skein.toml that fails its own check: %v", fail.Cause))
		}
	}
	con.Change("write %s  %s", formation.FileName, p.What)
	con.Change("write %s", filepath.FromSlash(p.Runlog))
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(names.Expand(names.Tool+" {init} --apply"))))
	}
	if err := p.Apply(); err != nil {
		if w, ok := errors.AsType[*initfleet.WriteFailure](err); ok {
			switch w.What {
			case "write " + p.Toml:
				return ui.Die("could not write %s: %v", ui.Name(p.Toml), w.Cause)
			case "make docs/runs":
				return ui.Die("could not make docs/runs: %v", w.Cause)
			}
			return ui.Die("could not write %s: %v", filepath.FromSlash(p.Runlog), w.Cause)
		}
		return ui.Die("%v", err)
	}
	return ui.End(ui.Done("wrote " + formation.FileName + " and " + p.Runlog))
}

// init's flags, as AskInit names the ones it answered.
const (
	initProject = "name"
	initRepo    = "repo"
	initTeam    = "agents"
)

// AskInit is init's wizard, asked through a: at a terminal, the project's name, its
// repo and its team, each one no flag gave, with the answer init would
// take as the one return gives. It returns the flags answered, as name and
// value, so the line a yes to Apply? runs carries them; false when the
// person backed out. It asks nothing where Init would refuse: a folder
// with a skein.toml, or one it can't tell. given is whether a flag was.
func AskInit(a InitAsker, o InitOptions, given func(flag string) bool) ([][2]string, bool) {
	if !CanAsk() {
		return nil, true
	}
	dir, err := initfleet.Dir(o)
	if err != nil {
		return nil, true
	}
	if _, err := os.Stat(filepath.Join(dir, formation.FileName)); !errors.Is(err, fs.ErrNotExist) {
		return nil, true
	}
	var set [][2]string
	project := o.Project
	if !given(initProject) {
		got, ok := a.AskForText("The project's name", "lower case, as skein names it everywhere", initfleet.ProjectOf(dir), initfleet.CheckName)
		if !ok {
			return nil, false
		}
		project = got
		set = append(set, [2]string{initProject, got})
	}
	if !given(initRepo) {
		got, ok := a.AskForText("The repo", "owner/name, the one its agents work in", "me/"+project, initfleet.CheckRepo)
		if !ok {
			return nil, false
		}
		set = append(set, [2]string{initRepo, got})
	}
	if !given(initTeam) {
		got, ok := a.Pick("How many agents?", teamChoices(), "--"+initTeam)
		if !ok {
			return nil, false
		}
		set = append(set, [2]string{initTeam, got})
	}
	return set, true
}

// teamChoices are the teams init writes, one builder first.
func teamChoices() []look.Choice {
	var choices []look.Choice
	for _, t := range initfleet.Teams() {
		choices = append(choices, look.Choice{Label: t[0], Blurb: t[1], Value: t[0]})
	}
	return choices
}

// writeNew writes a file that must not be there yet.
func writeNew(path string, b []byte) error { return initfleet.WriteNew(path, b) }
