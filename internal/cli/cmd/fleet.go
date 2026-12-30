package cmd

// What plan, up, start, run and stop share: the roster resolved through
// roster.Effective (never formation.Agent's settings), what the
// launcher holds and what Claude says of each session, counted into the
// World the planner reads, R4's guards in order, and the start's files.

import (
	"cmp"
	"context"
	"errors"
	"time"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/talk"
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
	MachineInfo          = machine.Read         //nolint:gochecknoglobals // test seam: a test puts its own in its place, as the root walk of every command does
	phaseSource          = gitPhase             //nolint:gochecknoglobals // test seam: a test puts its own in its place
	fleetNow, fleetAfter = time.Now, time.After //nolint:gochecknoglobals // test seam: a test puts its own in its place
	newID                = spec.NewSessionID    //nolint:gochecknoglobals // test seam: a test puts its own in its place
	statusPoll           = 2 * time.Second      //nolint:gochecknoglobals // test seam: a test puts its own in its place
)

// gitPhase is the source of f's phase file, read through GitRead.
func gitPhase(d paths.Dirs, f *formation.Formation) (observe.PhaseSource, error) {
	return observe.PhaseSourceOf(GitRead, d, f)
}

// A crew is one project on this machine, read for a plan: loop.Crew, with
// what only the commands read beside it.
type crew struct {
	loop.Crew
	// ledger is the fleet's ledger as the round took it (takeLedger), which
	// every reader in the round reads; nil outside a round.
	ledger *ledger.Taken
	// once is the fleet's ledger as a command's one read takes it, on the
	// first ask (ledgerOnce); nil outside such a read.
	once func() ledger.Taken
	// focus is the command's last read of the operator's focus (mailbox).
	focus talk.Taken
	found account.Found
	// unheld is a stop's hold not made, no Engine having run here to keep one or
	// to make a round (holdStopped).
	unheld bool
	// report is the status the world was read from, with its runtime readings.
	report  StatusReport
	budgets budgetsKept
	// by is when the command's own --wait ends, zero where it has none: no hand-off to the Engine is waited on past it and enginecmd.Margin.
	by time.Time
	// turn is the fleet's turn the command holds, which its starts step
	// out of while they launch; nil for a round, which holds its own.
	turn *heldTurn
	// of is the agents the round read, none where it read the whole fleet.
	of []string
	// turns are the turns begun since the rounds read their agents, which
	// the readings they put say; every opened crew has them (withHost).
	turns *begunTurns
	// phaseAhead is plan's and up's fresh phase read, begun before the
	// fleet's read (aheadPhase); nil until then.
	phaseAhead *lifecycle.PhaseAhead
	// lines is a round's own session (roundLines), nil for the process's.
	lines *look.Session
	// planted is the fault a test plants in this fleet's rounds
	// (loop.PlantedFault), nil for none.
	planted func(context.Context)
	// roundLimit is that fault's own limit for a round (loop.PlantedLimit),
	// 0 for [engine] round_limit.
	roundLimit time.Duration
	// restedAt is when the Engine stopped by itself, where fl's worker is
	// its first since, zero else (rested.go).
	restedAt time.Time
	// tree is the agents a fleet start or stop of an agent acts on, its own
	// tree, its of nil for every one, and treeNote the plan's note that says so (keepToTree).
	tree     askedFor
	treeNote string
	// starting is a fleet start's lines, said as they land; nil for any other command.
	starting *startLines
	// meant is who a fleet start's first plan would have started, where the
	// fleet moved from it; nil for any other.
	meant []string
}

// openFleet reads the project at file: its config, kept while its files
// stand and shared with the commands after it (keptTree), its launcher and
// the machine's config homes, with d the folders its command read at its
// start. A failure has been printed, and code says how.
func openFleet(d paths.Dirs, file string) (*crew, int) {
	return openFleetIn(context.Background(), d, file) //nolint:forbidigo // a command a person runs, in the process's own environment
}

// openFleetIn is openFleet in the environment ctx carries.
func openFleetIn(ctx context.Context, d paths.Dirs, file string) (*crew, int) {
	t, code := keptTree(d, file) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if t == nil {
		return nil, code
	}
	l, err := projectLaunchers(d, t)
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("%s: %v", t.Formation.Path(), err))
	}
	found, homes, _, err := machineHomesIn(ctx, d)
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("could not find Claude's config homes: %v", err))
	}
	cswap, err := switcherIn(ctx)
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
// state folder. The launchers are each command's own, since a launcher may
// keep what one command read; which one each agent and kind names is the
// tree's, resolved once (roster.Tree.Launchers).
func projectLaunchers(d paths.Dirs, t *roster.Tree) (spec.Launcher, error) {
	f := t.Formation
	if d.State == "" {
		return nil, errors.New("skein's state folder is not known, where the launchers keep their records")
	}
	o := spec.LauncherOptions{SupersetProject: f.SupersetProject(), Records: d.State, Folder: rosterFolder(d, f), Layout: f.WorkspaceLayout, Alive: statusRead{dirs: d}.sessionAlive(f)}
	pk := t.Launchers()
	by := map[string]spec.Launcher{}
	for _, n := range pk.Names {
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
		if n, ok := pk.Agents[agent]; ok {
			return n
		}
		if m := instanceName.FindStringSubmatch(agent); m != nil {
			return pk.Kinds[m[1]]
		}
		return ""
	}}, nil
}

// callerOf is who runs the command of ctx, as caller names them: the caller
// of the Command ctx carries, else this process's.
func callerOf(ctx context.Context) string {
	if a := commandOf(ctx); a != nil {
		return cmp.Or(a.agent, formation.Operator)
	}
	return caller()
}

// callerUnread is who runs work that names no caller in a process of several
// fleets. No agent can have the name, since a roster refuses it with its
// space, and it is not the operator's, so a check of who asks refuses it.
const callerUnread = "caller unread"

// caller is who runs this command: the agent whose session it is, or the
// operator. A process of several fleets is no agent's session and no
// person's command, so there it is callerUnread.
func caller() string {
	if environ.Several() {
		return callerUnread
	}
	if a := agentEnv(); a != "" {
		return a
	}
	return formation.Operator
}
