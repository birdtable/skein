package loop

import (
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/logins"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/plan"
)

// A Crew is one project on this machine, read for a round: its roster and
// config, its launcher, the agents as planned and the world they were
// planned from, and what the command running the round asked for.
type Crew struct {
	// Dirs is skein's folders, read once at the command's start.
	Dirs paths.Dirs
	// Tree is the project's effective config, and Roster its skein.toml.
	Tree   *config.Tree
	Roster *formation.Formation
	// Launcher is the project's launchers as one.
	Launcher spec.Launcher
	// SweepOnly is a send's agent: a read sweeps only its notes.
	SweepOnly string
	// Homes is the machine's config homes of the runtime, and Switcher the
	// folder where the account switcher keeps its files.
	Homes    []spec.Home
	Switcher string
	// Agents are the roster's, then the instances running, as planned.
	Agents []plan.Agent
	World  plan.World
	// Reads is what each home's session list read.
	Reads []spec.SessionRead
	// Watching is up --apply --watch's crew: what releases a stop's hold
	// is then a person's up --apply, never the command that is running.
	Watching bool
	// Releases is plan's and up's crew: their round lifts a stop's hold
	// before it acts, so a dry run counts the held agent as a start.
	// send and the rest plan without lifting one. PhaseRead is set once
	// the crew read the phase, so a releasing crew's first read is fresh.
	Releases, PhaseRead bool
	// Taken is, by agent, how far into its inbox the notes its start
	// carries go, taken once the launch succeeds.
	Taken map[string]int
	// PastLimit and Account are the command's --past-limit and --account:
	// the read marks each roster agent with them, so every plan the
	// command makes asks again.
	PastLimit bool
	Account   string
	// Now is the clock, set at open: the guards, plans, folders, watch and
	// park read it.
	Now func() time.Time
	// WatchLog is --log: the day log the watch takes under its lock.
	WatchLog string
	// FolderReads is what deciding an agent's folder reads, and GitWrite
	// what clones, adds a worktree and copies ignored files: nil does none,
	// and a step that needs one fails saying so.
	FolderReads lifecycle.Reads
	GitWrite    workspace.GitWrite
	// ReadRepo reads whether git reaches a repo, and ReadLogin whether a
	// config home is signed in, nil reading none.
	ReadRepo  doctor.Repo
	ReadLogin logins.Login
}
