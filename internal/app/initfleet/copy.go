package initfleet

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/facts/roster/edit"
	"github.com/birdtable/skein/internal/facts/starterfile"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// kindsDir is the folder a fleet's kinds are in, beside its skein.toml.
const kindsDir = "kinds"

// copied is p with the setup of the fleet called from in place of the starter:
// its skein.toml, under name and p's repo, and its kinds. The copy is checked
// beside from's own files, which its kinds are, and left is what it leaves out.
func (m Maker) copied(p Plan, name, from string) (_ Plan, left []string, err error) {
	if m.RosterOf == nil {
		return p, nil, errors.New("skein's list of fleets can't be read here")
	}
	cant := func(err error) error { return fmt.Errorf("%s's setup can't be copied: %w", from, err) }
	at, err := m.RosterOf(from)
	if err != nil {
		return p, nil, cant(err)
	}
	f, err := rostertree.LoadRoster(paths.Dirs{Home: m.Home}, at)
	if err != nil {
		return p, nil, cant(err)
	}
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return p, nil, cant(err)
	}
	src, err := files.Read(at, rostertree.MaxFile)
	if err != nil {
		return p, nil, cant(err)
	}
	agents := make([]edit.Agent, 0, len(f.Agents))
	for _, a := range f.Agents {
		agents = append(agents, edit.Agent{Name: a.Name, Kind: a.Role, InRepo: a.Repo != ""})
	}
	body, left, err := edit.CopySetup(src, name, p.Repo, agents)
	if err != nil {
		return p, nil, cant(err)
	}
	if f, err = rostertree.ParseRoster(at, body); err != nil {
		return p, nil, cant(err)
	}
	if p.Kinds, err = starterfile.Files(filepath.Join(filepath.Dir(at), kindsDir), rostertree.MaxFile, ".toml", ".md"); err != nil {
		return p, nil, cant(err)
	}
	for file := range p.Kinds {
		to := filepath.Join(p.Dir, kindsDir, file)
		if there, err := starterfile.Exists(to); err != nil {
			return p, nil, &Failure{Kind: FailRead, Path: to, Cause: err}
		} else if there {
			return p, nil, fmt.Errorf("%s/%s is there already, and a copy writes over nothing", kindsDir, file)
		}
	}
	p.Body, p.Launcher, p.Cap, p.Names = body, f.Launcher, f.Cap, namesOf(f)
	p.Who = fmt.Sprintf("%d agents, as %s has them", len(f.Agents), from)
	if len(f.Agents) == 1 {
		p.Who = "one agent, " + f.Agents[0].Name
	}
	return p, left, nil
}
