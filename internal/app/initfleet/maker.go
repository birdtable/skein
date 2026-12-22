package initfleet

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/facts/starterfile"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Why no fleet can live in a folder, in the words the app shows.
var (
	errNoFolder = errors.New("there is no such folder")
	errFile     = errors.New("that's a file, not a folder")
)

// Maker is the app's new fleet: init's own plan and its one writer, shown as
// the steps the app lists and carried out only by Apply.
type Maker struct {
	// Home is what a leading ~ in a typed folder stands for.
	Home string
}

// Dir is the folder a new fleet starts in: the current one.
func (Maker) Dir() string {
	d, err := Dir(Options{})
	if err != nil {
		return "."
	}
	return d
}

// Teams are who each team holds, in the order --team numbers them.
func (Maker) Teams() []string {
	var out []string
	for _, t := range Teams() {
		out = append(out, t[1])
	}
	return out
}

// Check is the name a fleet in dir takes and dir from ~, or why none can live
// there: a file, or a folder that is not there, since init makes none.
func (m Maker) Check(dir string) (name, shown string, err error) {
	dir, err = m.folder(dir)
	if err != nil {
		return "", "", err
	}
	return ProjectOf(dir), paths.Dirs{Home: m.Home}.Tilde(dir), nil
}

// Plan is what Apply would write for the team (1-based index into Teams),
// each file under dir, refused where Check refuses dir.
func (m Maker) Plan(dir string, team int) ([]string, error) {
	p, err := m.plan(dir, team)
	if err != nil {
		return nil, err
	}
	return []string{formation.FileName + "  " + p.What, p.Runlog + "  the run log"}, nil
}

func (m Maker) plan(dir string, team int) (Plan, error) {
	dir, err := m.folder(dir)
	if err != nil {
		return Plan{}, err
	}
	return Make(Options{Dir: dir, Team: team, Pin: DefaultPin})
}

// folder is the whole path of the folder typed, a leading ~ the home.
func (m Maker) folder(dir string) (string, error) {
	if rest, ok := strings.CutPrefix(filepath.ToSlash(dir), "~"); ok && m.Home != "" && (rest == "" || rest[0] == '/') {
		dir = filepath.Join(m.Home, rest)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", &Failure{Kind: FailDir, Cause: err}
	}
	there, err := starterfile.Exists(dir)
	if err == nil && !there {
		return "", errNoFolder
	}
	folder := false
	if err == nil {
		folder, err = starterfile.IsDir(dir)
	}
	if err != nil {
		return "", &Failure{Kind: FailRead, Path: dir, Cause: err}
	}
	if !folder {
		return "", errFile
	}
	return dir, nil
}

// Apply writes the plan, and nothing before it.
func (m Maker) Apply(_ context.Context, dir string, team int) error {
	p, err := m.plan(dir, team)
	if err != nil {
		return err
	}
	return p.Apply()
}
