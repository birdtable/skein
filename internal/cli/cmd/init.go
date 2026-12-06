package cmd

// init, a starter skein.toml and run log for a simple project.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// InitOptions are init's flags.
type InitOptions struct {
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

// Init writes skein.toml and docs/runs/<date>.md, under the rule that nothing
// changes without --apply: a dry run says what it would write. It refuses to
// write over a skein.toml that is there.
func Init(o InitOptions) int {
	dir, err := initDir(o)
	if err != nil {
		return ui.Die("could not tell which folder this is: %v", err)
	}
	project := o.Project
	if project == "" {
		project = folderProject(dir)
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
	if _, err := os.Stat(toml); err == nil {
		return ui.End(ui.Refused(ui.Name(toml) + " is there already, and init writes only a new one"))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ui.Die("could not read %s: %v", ui.Name(toml), err)
	}
	body, what := formation.Starter(project, o.Pin, repo), "1 agent (builder), launcher tmux, cap 1"
	switch {
	case o.Team == 0 || o.Team == 1:
	case o.Team < 0 || o.Team > formation.MaxTeam:
		return ending.As(ending.Usage, ui.Die("--team %d: a team here is 1 to %d agents, a lead and the rest under it", o.Team, formation.MaxTeam))
	default:
		body = formation.TeamStarter(project, o.Pin, repo, o.Team)
		what = fmt.Sprintf("%d agents (a lead, %s), launcher tmux, cap %d", o.Team, teamOf(o.Team), o.Team)
	}
	if _, err := formation.Parse(toml, body); err != nil {
		// what the check refuses is the person's flags, the starter's only parts that vary
		return ending.As(ending.Usage, ui.Die("init writes no skein.toml that fails its own check: %v", err))
	}
	runlog := filepath.Join("docs", "runs", now.Format("2006-01-02")+".md")

	con.Change("write %s  %s", formation.FileName, what)
	con.Change("write %s", runlog)
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(names.Expand(names.Tool+" {init} --apply"))))
	}
	if err := writeNew(toml, body); err != nil {
		return ui.Die("could not write %s: %v", ui.Name(toml), err)
	}
	log := "# Run log, " + now.Format("2 January 2006") + "\n\nEach agent writes a `NOW (<name>):` line here as it works.\n"
	if err := os.MkdirAll(filepath.Join(dir, "docs", "runs"), 0o750); err != nil {
		return ui.Die("could not make docs/runs: %v", err)
	}
	if err := writeNew(filepath.Join(dir, runlog), []byte(log)); err != nil && !errors.Is(err, fs.ErrExist) {
		return ui.Die("could not write %s: %v", runlog, err)
	}
	return ui.End(ui.Done("wrote " + formation.FileName + " and " + runlog))
}

// initDir is the project's folder: o.Dir, or the current one.
func initDir(o InitOptions) (string, error) {
	if o.Dir != "" {
		return o.Dir, nil
	}
	return os.Getwd()
}

// folderProject is the project name a folder gives: its name, lower case,
// with what a name can't hold as hyphens.
func folderProject(dir string) string {
	return strings.Trim(notName.ReplaceAllString(strings.ToLower(filepath.Base(dir)), "-"), "-")
}

// init's flags, as AskInit names the ones it answered.
const (
	initProject = "project"
	initRepo    = "repo"
	initTeam    = "team"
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
	dir, err := initDir(o)
	if err != nil {
		return nil, true
	}
	if _, err := os.Stat(filepath.Join(dir, formation.FileName)); !errors.Is(err, fs.ErrNotExist) {
		return nil, true
	}
	var set [][2]string
	project := o.Project
	if !given(initProject) {
		got, ok := a.AskForText("The project's name", "lower case, as skein names it everywhere", folderProject(dir), checkName)
		if !ok {
			return nil, false
		}
		project = got
		set = append(set, [2]string{initProject, got})
	}
	if !given(initRepo) {
		got, ok := a.AskForText("The repo", "owner/name, the one its agents work in", "me/"+project, checkRepo)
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
	choices := []look.Choice{{Label: "1", Blurb: "a builder", Value: "1"}}
	for n := 2; n <= formation.MaxTeam; n++ {
		v := strconv.Itoa(n)
		choices = append(choices, look.Choice{Label: v, Blurb: "a lead, " + teamOf(n), Value: v})
	}
	return choices
}

// checkName refuses a project name the roster's check would.
func checkName(s string) error {
	if !formation.IsName(s) {
		return errors.New("a-z, 0-9 and hyphens, starting with a letter, at most 40")
	}
	return nil
}

// checkRepo refuses a repo that is not owner/name.
func checkRepo(s string) error {
	if !formation.IsRepo(s) {
		return errors.New("owner/name, as me/acme")
	}
	return nil
}

// teamOf says who is under the lead in a team of n.
func teamOf(n int) string {
	if n == 2 {
		return "a builder"
	}
	if n == 3 {
		return "a builder and e2e"
	}
	return fmt.Sprintf("%d builders and e2e", n-2)
}

// writeNew writes a file that must not be there yet.
func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // a project file, read by people
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
