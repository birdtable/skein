// Package initfleet is what skein init writes for a new project, worked out
// and checked before anything is written: a starter skein.toml and a run log.
// The command and the app's new-fleet steps both plan here and both write
// through Plan.Apply, the one writer, so the app shows the plan init would
// carry out and nothing else.
package initfleet

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/facts/roster/edit"
	"github.com/birdtable/skein/internal/facts/starterfile"
	"github.com/birdtable/skein/internal/formation"
)

// DefaultPin is the skein version a new project pins where nobody says one.
const DefaultPin = "0.1"

// Options are init's flags.
type Options struct {
	// Dir is the project's folder, "" for the current one.
	Dir string
	// Project is the project's name, "" for the folder's.
	Project string
	// Repo is the owner/name the builder works in, "" for me/<project>.
	Repo string
	// Pin is the skein version the project pins.
	Pin string
	// Now is today, for the run log's name. Zero is the clock's.
	Now time.Time
	// Team is how many agents to start with: 1, the default, is one builder;
	// 2 to formation.MaxTeam a lead with builders under it, and from 3 an
	// e2e agent beside them.
	Team int
}

var notName = regexp.MustCompile(`[^a-z0-9-]+`)

// A Plan is what init would write, worked out and checked and not yet
// written: the app shows it as its plan, and Apply is the one writer both it
// and the command use.
type Plan struct {
	// Dir is the project's folder.
	Dir string
	// Toml is the roster's path, Body what goes in it and What its one-line
	// description.
	Toml, What string
	Body       []byte
	// Who is who it lists, by name where it is one, for the app; Agents is
	// the command's words for them, Launcher what starts them, Cap how many run at
	// once, and Repo the owner/name they work in.
	Who, Agents, Launcher, Repo string
	Cap                         int
	// Names are the agents it lists.
	Names []string
	// Runlog is the run log's path under Dir, with / on every system, Log what goes in it.
	Runlog, Log string
	// Kinds are the files put in kinds/, by name: a copied setup's.
	Kinds map[string][]byte
	// AsksTrust is whether a start leaves Claude's trust to a person, as a copied
	// setup's trust_folders = false has it.
	AsksTrust bool
}

// Kind is what a refused plan was refused for.
type Kind int

// The ways a plan is refused.
const (
	FailDir Kind = iota
	FailExists
	FailRead
	FailTeam
	FailCheck
)

// Failure is a plan init refuses, by what it refused.
type Failure struct {
	Kind  Kind
	Path  string
	Team  int
	Cause error
}

// Error says it as the command does, without its colours.
func (e *Failure) Error() string {
	switch e.Kind {
	case FailDir:
		return fmt.Sprintf("could not tell which folder this is: %v", e.Cause)
	case FailExists:
		return e.Path + " is there already, and init writes only a new one"
	case FailRead:
		return fmt.Sprintf("could not read %s: %v", e.Path, e.Cause)
	case FailTeam:
		return fmt.Sprintf("--agents %d: a team here is 1 to %d agents, a lead and the rest under it", e.Team, formation.MaxTeam)
	case FailCheck:
	}
	return fmt.Sprintf("init writes no skein.toml that fails its own check: %v", e.Cause)
}

// Make is what init would write for o, reading only: the folder, whether a
// skein.toml is already in it, and the starter's own check.
func Make(o Options) (Plan, error) {
	dir, err := Dir(o)
	if err != nil {
		return Plan{}, &Failure{Kind: FailDir, Cause: err}
	}
	project := o.Project
	if project == "" {
		project = ProjectOf(dir)
	}
	repo := o.Repo
	if repo == "" {
		repo = "me/" + project
	}
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	toml := filepath.Join(dir, formation.FileName)
	if there, err := starterfile.Exists(toml); err != nil {
		return Plan{}, &Failure{Kind: FailRead, Path: toml, Cause: err}
	} else if there {
		return Plan{}, &Failure{Kind: FailExists, Path: toml}
	}
	body, lead := formation.Starter(project, o.Pin, repo), "1 agent (builder-1)"
	switch {
	case o.Team == 0 || o.Team == 1:
	case o.Team < 0 || o.Team > formation.MaxTeam:
		return Plan{}, &Failure{Kind: FailTeam, Team: o.Team}
	default:
		body = formation.TeamStarter(project, o.Pin, repo, o.Team)
		lead = fmt.Sprintf("%d agents (a lead, %s)", o.Team, TeamOf(o.Team))
	}
	f, err := rostertree.ParseRoster(toml, body)
	if err != nil {
		// what the check refuses is the person's flags, the starter's only parts that vary
		return Plan{}, &Failure{Kind: FailCheck, Cause: err}
	}
	who := "one agent, " + f.Agents[0].Name
	if n := len(f.Agents); n > 1 {
		who = fmt.Sprintf("%d agents, a lead, %s", n, TeamOf(n))
	}
	what := fmt.Sprintf("%s, launcher %s, cap %d", lead, f.Launcher, f.Cap)
	return Plan{Dir: dir, Toml: toml, Body: body, What: what,
		Who: who, Agents: lead, Launcher: f.Launcher, Cap: f.Cap, Repo: repo, Names: namesOf(f),
		Runlog: "docs/runs/" + now.Format("2006-01-02") + ".md",
		Log:    "# Run log, " + now.Format("2 January 2006") + "\n\nEach agent writes a `NOW (<name>):` line here as it works.\n"}, nil
}

// namesOf are the agents f lists, by name.
func namesOf(f *formation.Formation) []string {
	out := make([]string, len(f.Agents))
	for i, a := range f.Agents {
		out[i] = a.Name
	}
	return out
}

// WriteFailure is a write of Apply that failed, with the file it was for.
type WriteFailure struct {
	What  string
	Cause error
}

func (e *WriteFailure) Error() string { return fmt.Sprintf("could not %s: %v", e.What, e.Cause) }

// Apply writes the plan: the roster, then the run log's folder and file. It is
// the one place init writes; a run log that is there already is left.
func (p Plan) Apply() error {
	if err := edit.Create(p.Toml, p.Body); err != nil {
		return &WriteFailure{What: "write " + p.Toml, Cause: err}
	}
	if len(p.Kinds) > 0 {
		if err := starterfile.MakeDir(filepath.Join(p.Dir, kindsDir)); err != nil {
			return &WriteFailure{What: "make " + kindsDir, Cause: err}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(p.Kinds)) {
		if err := starterfile.WriteNew(filepath.Join(p.Dir, kindsDir, name), p.Kinds[name]); err != nil {
			return &WriteFailure{What: "write " + kindsDir + "/" + name, Cause: err}
		}
	}
	if err := starterfile.MakeDir(filepath.Join(p.Dir, "docs", "runs")); err != nil {
		return &WriteFailure{What: "make docs/runs", Cause: err}
	}
	if err := starterfile.WriteNew(filepath.Join(p.Dir, p.Runlog), []byte(p.Log)); err != nil && !errors.Is(err, fs.ErrExist) {
		return &WriteFailure{What: "write " + p.Runlog, Cause: err}
	}
	return nil
}

// Dir is the project's folder by its full path: o.Dir, or the current one. A
// folder given as "." has a name only that way (ProjectOf).
func Dir(o Options) (string, error) {
	if o.Dir != "" {
		return filepath.Abs(o.Dir)
	}
	return starterfile.Cwd()
}

// ProjectOf is the project name a folder gives: its name, lower case, with
// what a name can't hold as hyphens.
func ProjectOf(dir string) string {
	return strings.Trim(notName.ReplaceAllString(strings.ToLower(filepath.Base(dir)), "-"), "-")
}

// Teams are the teams init writes, as the value --team takes and who is in
// it: one builder first.
func Teams() [][2]string {
	teams := [][2]string{{"1", "a builder"}}
	for n := 2; n <= formation.MaxTeam; n++ {
		teams = append(teams, [2]string{strconv.Itoa(n), "a lead, " + TeamOf(n)})
	}
	return teams
}

// TeamOf says who is under the lead in a team of n.
func TeamOf(n int) string {
	if n == 2 {
		return "a builder"
	}
	if n == 3 {
		return "a builder and e2e"
	}
	return fmt.Sprintf("%d builders and e2e", n-2)
}

// CheckName refuses a project name the roster's check would.
func CheckName(s string) error {
	if !formation.IsName(s) {
		return errors.New("a-z, 0-9 and hyphens, starting with a letter, at most 40")
	}
	return nil
}

// CheckRepo refuses a repo that is not owner/name.
func CheckRepo(s string) error {
	if !formation.IsRepo(s) {
		return errors.New("owner/name, as me/acme")
	}
	return nil
}
