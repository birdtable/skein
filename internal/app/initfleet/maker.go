package initfleet

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/facts/starterfile"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Why no fleet can live in a folder, in the words the app shows.
var (
	errNoFolder = errors.New("there is no such folder")
	errFile     = errors.New("that's a file, not a folder")
	errTaken    = errors.New("this folder already has a " + formation.FileName + ": Add a fleet takes it as it is")
	errNoRoster = errors.New("this folder has no " + formation.FileName + ": New fleet writes one")
	errName     = errors.New("the folder's name becomes the fleet's name, and it must start with a letter, a to z")
)

// Maker is the app's new fleet: init's own plan and its one writer, shown as
// the steps the app lists and carried out only by Apply.
type Maker struct {
	// Home is what a leading ~ in a typed folder stands for.
	Home string
	// Free is why the fleet whose roster is at the path given can't take the
	// name: another fleet here has it, or that could not be read. Asked before
	// anything is written; nil asks nothing.
	Free func(name, roster string) error
	// Ready makes this machine ready for the fleet whose roster is at the
	// path given, as skein fleet init does in its folder.
	Ready func(ctx context.Context, roster string) error
}

// Dir is the folder a new fleet starts in: the current one.
func (Maker) Dir() string {
	d, err := Dir(Options{})
	if err != nil {
		return "."
	}
	return d
}

// Here is the fleet whose skein.toml is in Dir, and false where there is none
// or it can't be read: skein check says why, and no fleet is guessed.
func (m Maker) Here() (string, bool) {
	f, err := rostertree.LoadRoster(paths.Dirs{Home: m.Home}, filepath.Join(m.Dir(), formation.FileName))
	if err != nil {
		return "", false
	}
	return f.Project, true
}

// Teams are who each team holds, in the order --team numbers them.
func (Maker) Teams() []string {
	var out []string
	for _, t := range Teams() {
		out = append(out, plainTeam(t[1]))
	}
	return out
}

// plainTeam is a team in words a person new to skein knows: e2e is an agent's
// name.
func plainTeam(team string) string {
	return strings.ReplaceAll(team, "e2e", "a tester called e2e")
}

// Check is the name a fleet in dir takes and dir from ~, or why none can live
// there: a file, a folder that is not there, since init makes none, one with a
// fleet already, or one whose name no fleet can take.
func (m Maker) Check(dir string) (name, shown string, err error) {
	p, err := m.plan(dir, 1)
	if err != nil {
		return "", "", err
	}
	dir = p.Dir
	return ProjectOf(dir), paths.Dirs{Home: m.Home}.Tilde(dir), nil
}

// Plan is what Apply would write for the team (1-based index into Teams),
// each file under dir, refused where Check refuses dir.
func (m Maker) Plan(dir string, team int) ([]string, error) {
	p, err := m.plan(dir, team)
	if err != nil {
		return nil, err
	}
	return []string{
		fmt.Sprintf("%s  %s, run in %s, at most %d at once", formation.FileName, plainTeam(p.Agents), p.Launcher, p.Cap),
		p.Runlog + "  the run log",
		fmt.Sprintf("Its agents work in the repo %q, which stands in for yours: put your repo's owner/name in %s before you start it.", p.Repo, formation.FileName),
		"And on this computer, by " + names.Tool + " " + names.Init + ", which the app runs: skein's plugin where it is missing, and the fleet in skein's own list.",
		"Not written here: Claude's trust for the folders its agents work in. " + names.Expand(names.Tool+" {up}") + " writes that, before each agent starts.",
	}, nil
}

// Found is the name of the fleet whose skein.toml is in dir and dir from ~, or
// why it can't be added: no such file, one that can't be read, or a name
// another fleet here has. dir may name the file itself. It writes nothing.
func (m Maker) Found(dir string) (name, shown string, err error) {
	dir, roster, err := m.roster(dir)
	if err != nil {
		return "", "", err
	}
	f, err := rostertree.LoadRoster(paths.Dirs{Home: m.Home}, roster)
	if err != nil {
		return "", "", fmt.Errorf("its %s can't be used: %w", formation.FileName, err)
	}
	if m.Free != nil {
		if err := m.Free(f.Project, roster); err != nil {
			return "", "", err
		}
	}
	return f.Project, paths.Dirs{Home: m.Home}.Tilde(dir), nil
}

// Add makes this machine ready for the fleet in dir, as skein fleet init does
// in a folder that has one, once Found takes it. It writes nothing in dir.
func (m Maker) Add(ctx context.Context, dir string) error {
	if _, _, err := m.Found(dir); err != nil || m.Ready == nil {
		return err
	}
	_, roster, err := m.roster(dir)
	if err != nil {
		return err
	}
	return m.Ready(ctx, roster)
}

// roster is the folder typed and the skein.toml in it, or why there is none.
func (m Maker) roster(typed string) (dir, roster string, err error) {
	if in := strings.Trim(typed, `"`); filepath.Base(in) == formation.FileName {
		typed = filepath.Dir(in)
	}
	if dir, err = m.folder(typed); err != nil {
		return "", "", err
	}
	roster = filepath.Join(dir, formation.FileName)
	switch there, err := starterfile.Exists(roster); {
	case err != nil:
		return "", "", &Failure{Kind: FailRead, Path: roster, Cause: err}
	case !there:
		return "", "", errNoRoster
	}
	return dir, roster, nil
}

func (m Maker) plan(dir string, team int) (Plan, error) {
	dir, err := m.folder(dir)
	if err != nil {
		return Plan{}, err
	}
	p, err := Make(Options{Dir: dir, Team: team, Pin: DefaultPin})
	if fail := (*Failure)(nil); errors.As(err, &fail) {
		switch fail.Kind {
		case FailExists:
			return p, errTaken
		case FailCheck: // the folder's name is all of the starter that varies here
			return p, errName
		case FailDir, FailRead, FailTeam:
		}
	}
	if err == nil && m.Free != nil {
		err = m.Free(ProjectOf(p.Dir), p.Toml)
	}
	return p, err
}

// notInNames is what no Windows name holds: a path with one of these that
// can't be read names no folder. Elsewhere such a path reads as any other.
const notInNames = "\"<>|?*"

// folder is the whole path of the folder typed, a leading ~ the home, and the
// quotes Windows puts around a copied path taken off.
func (m Maker) folder(dir string) (string, error) {
	if in, ok := strings.CutPrefix(dir, `"`); ok && strings.HasSuffix(in, `"`) {
		dir = strings.TrimSuffix(in, `"`)
	}
	if rest, ok := strings.CutPrefix(filepath.ToSlash(dir), "~"); ok && m.Home != "" && (rest == "" || rest[0] == '/') {
		dir = filepath.Join(m.Home, rest)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", &Failure{Kind: FailDir, Cause: err}
	}
	there, err := starterfile.Exists(dir)
	if err == nil && !there || err != nil && strings.ContainsAny(dir, notInNames) {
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

// Apply writes the plan, and nothing before it, then makes this machine ready
// for the fleet. A failure of the second leaves the fleet written, and says so.
func (m Maker) Apply(ctx context.Context, dir string, team int) error {
	p, err := m.plan(dir, team)
	if err != nil {
		return err
	}
	if err := p.Apply(); err != nil || m.Ready == nil {
		return err
	}
	if err := m.Ready(ctx, p.Toml); err != nil {
		return fmt.Errorf("the fleet is written, but this computer isn't set up for it (%w). Run skein fleet init in %s", err, dir)
	}
	return nil
}
