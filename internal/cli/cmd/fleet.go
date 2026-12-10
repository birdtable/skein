package cmd

// What plan, up, start, run and stop share: the roster resolved through
// config.Effective (never formation.Agent's settings), what the
// launcher holds and what Claude says of each session, counted into the
// World the planner reads, R4's guards in order, and the start's files.

import (
	"errors"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/phase"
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
	fleetNow, fleetAfter = time.Now, time.After //nolint:gochecknoglobals // test seam: a test puts its own in its place
	newID                = spec.NewSessionID    //nolint:gochecknoglobals // test seam: a test puts its own in its place
	statusPoll           = 2 * time.Second      //nolint:gochecknoglobals // test seam: a test puts its own in its place
)

// A crew is one project on this machine, read for a plan: loop.Crew, with
// what only the commands read beside it.
type crew struct {
	loop.Crew
	found account.Found
	// report is the status the world was read from, with its runtime readings.
	report StatusReport
	// budgets is the budgets a round last read, and when: a worker asks the
	// Engine for the usage behind them once a minute, not each round.
	budgets budgetsKept
	// by is when the command's own --wait ends, zero where it has none:
	// no hand-off to the Engine is waited on past it and enginecmd.Margin.
	by time.Time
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
	cswap, err := account.Dir()
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("could not tell where the account switcher keeps its files: %v", err))
	}
	gitread.SetStatusTimeout(machineOf(t.Machine).Git.Timeout())
	gitread.SetFetchTimeout(machineOf(t.Machine).Git.FetchTimeoutDur())
	return asked(withHost(&crew{Dirs: d, Tree: t, Roster: t.Formation, Launcher: l, Homes: homes, Switcher: cswap, Now: fleetNow, GitWrite: GitWrite, found: found})), 0
}

// rosterFolder is the folder a start of a named agent runs in, as spec
// computes it under dirs, "" for a name the roster does not hold: what a launcher
// looks an old record's folder up by.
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
// or a kind names, as one Mux, keeping their records under d's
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
	if a := agentEnv(); a != "" {
		return a
	}
	return formation.Operator
}
