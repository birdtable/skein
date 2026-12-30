package loop

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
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
	Tree   *roster.Tree
	Roster *formation.Formation
	// Launcher is the project's launchers as one.
	Launcher spec.Launcher
	// SweepOnly is a send's agent: a read counts and kicks no agent's
	// notes, since the send sweeps and counts its agent's once (SweepFor)
	// and nudges it, and the others' are the Engine's worker's.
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
	// Watching is the crew of the Engine's rounds: what releases a stop's
	// hold is then a person's up, never the round that is running.
	Watching bool
	// NotesOnce is a command that reads the fleet again while it waits, as
	// stop does for a stand-down (Settled sets it): each agent's held notes
	// are asked at its next read, and its reads after answer from that, past
	// what it drops.
	NotesOnce bool
	// Unread is the Engine answering with something that could not be read,
	// as the command said: none of its Commands is handed to it.
	Unread bool
	// LedgerLater is a dry run of what starts the Engine, which keeps
	// the ledger: its plan checks no start until the Engine answers.
	LedgerLater bool
	// Releases is plan's and up's crew: their round lifts a stop's hold
	// before it acts, so a dry run counts the held agent as a start.
	// send and the rest plan without lifting one. PhaseRead is set once
	// the crew read the phase, so a releasing crew's first read is fresh.
	Releases, PhaseRead bool
	// Handed is another's up applied here, by the Engine's worker: it lifts
	// no hold, so a stop made since the hand-off stands. An up that plans
	// once more, since the fleet moved, sets it for that plan.
	Handed bool
	// Taken is, by agent, how far into its inbox the notes its start
	// carries go, taken once the launch succeeds.
	Taken map[string]int
	// DiskWaits is, by agent, when each start a worker's rounds queued on
	// the disk floor began to wait there, kept across its rounds, so one wait
	// asks the Engine's prune for one run.
	DiskWaits map[string]time.Time
	// Lived is what was read of each down agent's folder, one record for a
	// worker's rounds and the Commands it applies (live_kept.go); nil, a
	// command's own plan, keeps nothing.
	Lived *LiveKept
	// Again reads one agent again just before a park or a stand-down acts
	// on what the crew read of it (again.go); nil reads nothing again.
	Again ReadAgain
	// PastLimit and Account are the command's --past-limit and --account:
	// the read marks each roster agent with them, so every plan the
	// command makes asks again.
	PastLimit bool
	Account   string
	// Rows sends the agents' state to skein-engine each round, the Engine's
	// worker's crew's; nil sends none.
	Rows RowSender
	// AgentRows are the fleet's agent rows as the Engine keeps them, a
	// send's crew's: a kept world they vouch for is taken older (keptReach).
	// nil asks none.
	AgentRows func(ctx context.Context) ([]spec.AgentState, error)
	// Given is the Engine's reading this command took a moment ago, a send's
	// crew's: ReadKept takes its world from it and asks for none. nil asks.
	Given *spec.EngineReading
	// Mark is where the ledger stood before a watch's round read the world:
	// the round keeps what it read for the commands between rounds, keyed
	// to it (snapshot.go).
	Mark plan.Mark
	// ReadAt is when the last read of the whole fleet ended: a read of some
	// agents (ReadAgents) leaves it, as the rest are as old as that.
	ReadAt time.Time
	// among is the agents a read under way is of, nil for the whole fleet.
	among *among
	// listed is the last read's listing, whose sessions and whether it was
	// read whole a kept world takes, and log the ledger as it answered the
	// read, whose answers a kept world takes too.
	listed Listing
	log    Log
	// Now is the clock, set at open: the guards, plans, folders, watch and
	// park read it.
	Now func() time.Time
	// Host reads and makes agents' folders, Words are the plan's lines for
	// those steps, and Logins the two login findings.
	Host   FolderHost
	Words  FolderWords
	Logins Logins
	// GitWrite clones, adds a worktree and copies ignored files: nil does
	// none, and a step that needs one fails saying so.
	GitWrite workspace.GitWrite
	// Say prints a line of the command running the round, and Dry says
	// whether it is a dry run, which writes nothing.
	Say Say
	Dry func() bool
	// By is who the crew's ledger lines name: plan.BySkein for the rounds
	// of the Engine's worker, which no person runs (AsRound), and for a
	// command the caller who ran it.
	By string
	// TicketState is a ticket's state as one comparable word.
	TicketState func(context.Context, string) (string, error)
	// Mail is the notes held for the agents.
	Mail Mail
	// Start is what a start takes from the machine.
	Start Starter
	// Stand is what a stop and a park do on the machine.
	Stand Stand
}

// AsRound marks c as the crew of the Engine's worker's rounds: they release
// no stop's hold (Watching), and the ledger lines they write name skein
// (By), whatever agent the worker's environment names, or none, and they
// keep what they read of a down agent's folder (Lived).
func (c *Crew) AsRound() {
	c.Watching, c.By, c.Lived = true, plan.BySkein, LiveOf(c.Dirs.State, c.Roster.Project)
}

// A RowSender sends a round's sights of its agents to skein-engine, the
// Host's rows sender as the wiring hands it in: what failed, nil when every
// send went through. After sends the sights, then the fleet's queue as the
// round's plan left it (QueueOf) and the round's timer, due after every.
type RowSender interface {
	Round(ctx context.Context, now time.Time, sights []spec.AgentSight) []error
	// SentAs is the machine the rows are sent as.
	SentAs() string
	After(ctx context.Context, now time.Time, sights []spec.AgentSight, q spec.QueueRound, every time.Duration) []error
}
