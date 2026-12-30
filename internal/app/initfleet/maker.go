package initfleet

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/app/rostertree"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/starterfile"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Why no fleet can live in a folder, in the words the app shows.
var (
	errNoFolder = errors.New("there is no such folder")
	errFile     = errors.New("that's a file, not a folder")
	errTaken    = errors.New("this folder already has a " + domainroster.FileName + ": Add a fleet takes it as it is")
	errNoRoster = errors.New("this folder has no " + domainroster.FileName + ": New fleet writes one")
	errName     = errors.New("the folder's name becomes the fleet's name, and it must start with a letter, a to z")
	errTyped    = errors.New("a fleet's name is lower case letters, digits and hyphens, and starts with a letter")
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
	// RepoAt reads the git repo dir is in; nil reads none.
	RepoAt func(ctx context.Context, dir string) Repo
	// RosterOf is the skein.toml of the fleet here called name; nil knows none.
	RosterOf func(name string) (string, error)
	// Look looks for the agents' program and the launchers here; nil looks
	// for none.
	Look func(ctx context.Context) (agent Tool, launchers []Tool)
	// Commits makes the one commit a person may ask for; nil offers none.
	Commits *Commits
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
	f, err := rostertree.LoadRoster(paths.Dirs{Home: m.Home}, filepath.Join(m.Dir(), domainroster.FileName))
	if err != nil {
		return "", false
	}
	return f.Project, true
}

// Repo is the git repo the folder typed is in.
func (m Maker) Repo(ctx context.Context, dir string) Repo {
	dir, err := m.folder(dir)
	if err != nil || m.RepoAt == nil {
		return Repo{}
	}
	r := m.RepoAt(ctx, dir)
	r.Top = paths.Dirs{Home: m.Home}.Tilde(r.Top)
	return r
}

// Tools are the agents' program and the launchers this computer has, on one
// line, "" where nothing looks.
func (m Maker) Tools(ctx context.Context) string {
	if m.Look == nil {
		return ""
	}
	return ToolWords(m.Look(ctx))
}

// Check is the name the fleet asked for takes and its folder from ~, or why
// none can live there: a file, a folder that is not there, since init makes none, one with a
// fleet already, or one whose name no fleet can take.
func (m Maker) Check(a Ask) (name, shown string, err error) {
	p, err := m.plan(a, "")
	if err != nil {
		return "", "", err
	}
	return cmp.Or(a.Name, ProjectOf(p.Dir)), paths.Dirs{Home: m.Home}.Tilde(p.Dir), nil
}

// Plan is what Apply would write for a, a line for each, refused where Check
// refuses it. Another line says so where its repo is a stand-in, since the
// folder has no origin to take it from.
func (m Maker) Plan(ctx context.Context, a Ask) ([]Line, error) {
	repo := m.origin(ctx, a)
	p, left, err := m.asked(a, repo)
	if err != nil {
		return nil, err
	}
	lines := []Line{{domainroster.FileName, "at the folder's top: " + p.Who}}
	if n := len(p.Kinds); n > 0 {
		what := fmt.Sprintf("%d files, as %s has them", n, a.From)
		if n == 1 {
			what = "1 file, as " + a.From + " has it"
		}
		lines = append(lines, Line{kindsDir + "/", what})
	}
	log := filepath.Join(p.Dir, filepath.FromSlash(p.Runlog))
	if there, err := starterfile.Exists(log); err != nil {
		return nil, &Failure{Kind: FailRead, Path: log, Cause: err}
	} else if !there { // Apply leaves one that is there as it is
		lines = append(lines, Line{runsDir, "the run log, where agents say what they do"})
	}
	trust := "each agent's folder, as it starts"
	if p.AsksTrust {
		trust = "not written: trust_folders is off, so Claude asks you"
	}
	lines = append(lines, Line{".claude plugin", "skein's plugin for Claude, on this computer"}, Line{"Claude's trust", trust})
	if len(left) > 0 {
		lines = append(lines, Line{"left out", a.From + "'s own " + strings.Join(left, ", ")})
	}
	if repo == "" {
		lines = append(lines, Line{"the repo", p.Repo + " stands in for yours: no origin was read here"})
	}
	return lines, nil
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
		return "", "", fmt.Errorf("its %s can't be used: %w", domainroster.FileName, err)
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
	if in := strings.Trim(typed, `"`); filepath.Base(in) == domainroster.FileName {
		typed = filepath.Dir(in)
	}
	if dir, err = m.folder(typed); err != nil {
		return "", "", err
	}
	roster = filepath.Join(dir, domainroster.FileName)
	switch there, err := starterfile.Exists(roster); {
	case err != nil:
		return "", "", &Failure{Kind: FailRead, Path: roster, Cause: err}
	case !there:
		return "", "", errNoRoster
	}
	return dir, roster, nil
}

// plan is init's plan for a, its agents working in repo, "" for the name that
// stands in for one.
func (m Maker) plan(a Ask, repo string) (Plan, error) {
	dir, err := m.folder(a.Dir)
	if err != nil {
		return Plan{}, err
	}
	p, err := Make(Options{Dir: dir, Project: a.Name, Repo: repo, Team: m.team(a), Pin: DefaultPin})
	if fail := (*Failure)(nil); errors.As(err, &fail) {
		switch fail.Kind {
		case FailExists:
			return p, errTaken
		case FailCheck: // the name is all of the starter that varies here
			if a.Name != "" {
				return p, errTyped
			}
			return p, errName
		case FailDir, FailRead, FailTeam:
		}
	}
	if err == nil && m.Free != nil {
		err = m.Free(cmp.Or(a.Name, ProjectOf(p.Dir)), p.Toml)
	}
	return p, err
}

// origin is the repo the agents asked for work in: the folder's origin, "" where
// none was read as owner/name.
func (m Maker) origin(ctx context.Context, a Ask) string {
	if o := m.Repo(ctx, a.Dir).Origin; domainroster.IsRepo(o) {
		return o
	}
	return ""
}

// asked is the plan for a, its setup another fleet's where a names one, and then
// what of that fleet's own it leaves out.
func (m Maker) asked(a Ask, repo string) (p Plan, left []string, err error) {
	if p, err = m.plan(a, repo); err != nil || a.From == "" {
		return p, nil, err
	}
	return m.copied(p, cmp.Or(a.Name, ProjectOf(p.Dir)), a.From)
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
// for the fleet, and says what is there now. A failure of the second leaves the
// fleet written, and says so.
func (m Maker) Apply(ctx context.Context, a Ask) (Made, error) {
	p, _, err := m.asked(a, m.origin(ctx, a))
	if err != nil {
		return Made{}, err
	}
	made, err := m.before(ctx, p)
	if err != nil {
		return Made{}, err
	}
	if err := p.Apply(); err != nil {
		return Made{}, err
	}
	if m.Ready != nil {
		if err := m.Ready(ctx, p.Toml); err != nil {
			return Made{}, fmt.Errorf("the fleet is written, but this computer isn't set up for it (%w). Run skein fleet init in %s", err, p.Dir)
		}
	}
	made.Branch, made.No = m.whyNot(ctx, made)
	return made, nil
}
