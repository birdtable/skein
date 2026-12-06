package cmd

// What plan, up, start, run and stop share: the roster resolved through
// config.Effective (never formation.Agent's settings, G-082), what the
// launcher holds and what Claude says of each session, counted into the
// World the planner reads, R4's guards in order, and the start's files.

import (
	"errors"
	"os"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/accounts"
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/phase"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// The seams the fleet commands read the machine through, which the tests
// replace: the launcher, the machine's memory and the clock.
var (
	launcherFor = func(name string, o spec.LauncherOptions) (spec.Launcher, error) {
		f, err := spec.Wired.Factory(name)
		if err != nil {
			return nil, err
		}
		o.Run = spec.Wired.Runner(name)
		return f(o), nil
	}
	machineInfo          = machine.Read         //nolint:gochecknoglobals // test seam: a test puts its own in its place
	phaseSource          = phase.SourceOf       //nolint:gochecknoglobals // test seam: a test puts its own in its place
	fleetNow, fleetAfter = time.Now, time.After //nolint:gochecknoglobals // test seam: a test puts its own in its place (B-604's first wait)
	newID                = spec.NewSessionID    //nolint:gochecknoglobals // test seam: a test puts its own in its place
	statusPoll           = 2 * time.Second      //nolint:gochecknoglobals // test seam: a test puts its own in its place
)

// A crew is one project on this machine, read for a plan.
type crew struct {
	// dirs is skein's folders, read once at the command's start (#3455).
	dirs      paths.Dirs
	tree      *config.Tree
	f         *formation.Formation
	l         spec.Launcher
	found     accounts.Found
	sweepOnly string // a send's agent: a read sweeps only its notes (#4013)
	homes     []spec.Home
	cswap     string
	// agents are the roster's, then the instances running, as planned.
	agents []plan.Agent
	world  plan.World
	// report is the status the world was read from, with its runtime readings (B-666).
	report StatusReport
	reads  []spec.SessionRead
	// watching is up --apply --watch's crew: what releases a stop's hold
	// is then a person's up --apply, never the command that is running.
	watching bool
	// releases is plan's and up's crew: their round lifts a stop's hold
	// before it acts, so a dry run counts the held agent as a start (#341).
	// send and the rest plan without lifting one.
	releases, phaseRead bool
	// taken is, by agent, how far into its inbox the notes its start
	// carries go, taken once the launch succeeds (G-104).
	taken map[string]int
	// pastLimit and account are this command's --past-limit (G-630) and
	// --account (G-621): read marks each roster agent with them, so every
	// plan this command makes asks again.
	pastLimit bool
	account   string
	now       func() time.Time // fleetNow, set at open: the guards, plans, folders, watch and park read it (#3534)
	// watchLog is --log: the day log the watch takes under its lock (#3527).
	watchLog string
}

// openFleet reads the project at file: its config, its launcher and the
// machine's config homes, with d the folders its command read at its start.
// A failure has been printed, and code says how.
func openFleet(d paths.Dirs, file string) (*crew, int) {
	t, code := loadTree(d, file)
	if t == nil {
		return nil, code
	}
	l, err := projectLaunchers(d, t)
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("%s: %v", t.Formation.Path(), err))
	}
	found, homes, _, err := machineHomes(d)
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("could not find Claude's config homes: %v", err))
	}
	cswap, err := accounts.Dir()
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("could not tell where the account switcher keeps its files: %v", err))
	}
	gitread.SetStatusTimeout(t.Machine.Git.Timeout())
	gitread.SetFetchTimeout(t.Machine.Git.FetchTimeoutDur())
	return &crew{dirs: d, tree: t, f: t.Formation, l: l, found: found, homes: homes, cswap: cswap, now: fleetNow}, 0
}

// rosterFolder is the folder a start of a named agent runs in, as spec
// computes it under dirs, "" for a name the roster does not hold: what a launcher
// looks an old record's folder up by (B-650).
func rosterFolder(dirs paths.Dirs, f *formation.Formation) func(string) string {
	return func(agent string) string {
		ag, ok := f.Agent(agent)
		if !ok {
			return ""
		}
		d, err := f.AgentDir(dirs, ag)
		if err != nil {
			return ""
		}
		return d
	}
}

// projectLaunchers is t's launchers: the project's, and each one an agent
// or a kind names (G-240), as one Mux, keeping their records under d's
// state folder.
func projectLaunchers(d paths.Dirs, t *config.Tree) (spec.Launcher, error) {
	f := t.Formation
	if d.State == "" {
		return nil, errors.New("skein's state folder is not known, where the launchers keep their records")
	}
	o := spec.LauncherOptions{SupersetProject: f.SupersetProject(), Records: d.State, Folder: rosterFolder(d, f), Layout: f.WorkspaceLayout, Alive: statusRead{dirs: d}.sessionAlive(f)}
	// An agent and a kind may share a name: an agent's is its own, and a
	// kind's is its instances'.
	agents, kinds := map[string]string{}, map[string]string{}
	names := []string{f.Launcher}
	for _, set := range []struct {
		names []string
		into  map[string]string
	}{{t.Agents(), agents}, {t.Kinds(), kinds}} {
		for _, n := range set.names {
			e, err := t.Resolve(n)
			if err != nil {
				continue
			}
			name := e.LauncherOr(f.Launcher)
			set.into[n] = name
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	by := map[string]spec.Launcher{}
	for _, n := range names {
		l, err := launcherFor(n, o)
		if err != nil {
			return nil, err
		}
		by[n] = l
	}
	if len(by) == 1 {
		return by[f.Launcher], nil
	}
	return &lifecycle.Mux{Default: f.Launcher, By: by, Pick: func(agent string) string {
		if n, ok := agents[agent]; ok {
			return n
		}
		if m := instanceName.FindStringSubmatch(agent); m != nil {
			return kinds[m[1]]
		}
		return ""
	}}, nil
}

// caller is who runs this command: the agent whose session it is, or the
// operator.
func caller() string {
	if a := os.Getenv("SKEIN_AGENT"); a != "" {
		return a
	}
	return formation.Operator
}
