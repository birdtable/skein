package loop

import (
	"context"
	"slices"
	"strings"
	"time"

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
	// Watching is up --apply --watch's crew: what releases a stop's hold
	// is then a person's up --apply, never the command that is running.
	Watching bool
	// NotesOnce is a command that reads the fleet again while it waits, as
	// stop does for a stand-down (Settled sets it): each agent's held notes
	// are asked at its next read, and its reads after answer from that, past
	// what it drops.
	NotesOnce bool
	// Unread is the Engine answering with something that could not be read,
	// as the command said: none of its Commands is handed to it.
	Unread bool
	// LedgerLater is a dry run whose --apply starts the Engine, which keeps
	// the ledger: its plan checks no start until the Engine answers.
	LedgerLater bool
	// Releases is plan's and up's crew: their round lifts a stop's hold
	// before it acts, so a dry run counts the held agent as a start.
	// send and the rest plan without lifting one. PhaseRead is set once
	// the crew read the phase, so a releasing crew's first read is fresh.
	Releases, PhaseRead bool
	// Lifts is the holds the crew's command lifts before its starts, each
	// agent's by when it was made, which its plan reads as lifted; nil where
	// it lifts none first. Where the Engine's worker applies a person's up or
	// start, the caller lifts none: it names them (HoldsArg), and the worker
	// plans the same in the fleet's turn and lifts each still as named before
	// its starts, so no round starts one between the lift and the command's
	// own starts and moves the plan, and a stop made since the hand-off, a
	// second one of the same agent too, stands.
	Lifts map[string]time.Time
	// Taken is, by agent, how far into its inbox the notes its start
	// carries go, taken once the launch succeeds.
	Taken map[string]int
	// DiskWaits is, by agent, when each start a worker's rounds queued on
	// the disk floor began to wait there, kept across its rounds, so one wait
	// asks the Engine's prune for one run.
	DiskWaits map[string]time.Time
	// PastLimit and Account are the command's --past-limit and --account:
	// the read marks each roster agent with them, so every plan the
	// command makes asks again.
	PastLimit bool
	Account   string
	// Rows sends the agents' state to skein-engine each round, the Engine's
	// worker's crew's; nil sends none.
	Rows RowSender
	// Mark is where the ledger stood before a watch's round read the world:
	// the round keeps what it read for the commands between rounds, keyed
	// to it (snapshot.go).
	Mark plan.Mark
	// listed is the last read's listing, whose sessions and whether it was
	// read whole a kept world takes.
	listed Listing
	// Now is the clock, set at open: the guards, plans, folders, watch and
	// park read it.
	Now func() time.Time
	// WatchLog is --log: the day log the watch takes under its lock.
	WatchLog string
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
// (By), whatever agent the worker's environment names, or none.
func (c *Crew) AsRound() { c.Watching, c.By = true, plan.BySkein }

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

// Lifted is whether the crew's command lifts agent's hold made at: the one
// it named, and not one made since.
func (c *Crew) Lifted(agent string, at time.Time) bool {
	named, ok := c.Lifts[agent]
	return ok && named.Equal(at)
}

// HoldsArg is Lifts as a Command carries them: agent@when, comma-separated,
// sorted; "" for none.
func (c *Crew) HoldsArg() string {
	named := make([]string, 0, len(c.Lifts))
	for agent, at := range c.Lifts {
		named = append(named, agent+"@"+at.UTC().Format(time.RFC3339Nano))
	}
	slices.Sort(named)
	return strings.Join(named, ",")
}

// LiftNamed sets Lifts to the holds arg names (HoldsArg), never nil, so a
// command that named none lifts none; a name that does not read is left
// out, and its hold stands.
func (c *Crew) LiftNamed(arg string) {
	c.Lifts = map[string]time.Time{}
	for h := range strings.SplitSeq(arg, ",") {
		agent, when, _ := strings.Cut(h, "@")
		if at, err := time.Parse(time.RFC3339Nano, when); err == nil && agent != "" {
			c.Lifts[agent] = at
		}
	}
}

// StillLifted is each agent whose hold, read from holds in the command's
// turn, is the one Lifts names, sorted: what the command lifts. With none
// named it reads nothing.
func (c *Crew) StillLifted(holds plan.Holds) ([]string, error) {
	if len(c.Lifts) == 0 {
		return nil, nil
	}
	held, err := holds.ReadStopped()
	if err != nil {
		return nil, err
	}
	var still []string
	for agent, h := range held {
		if c.Lifted(agent, h.At) {
			still = append(still, agent)
		}
	}
	slices.Sort(still)
	return still, nil
}

// StopSince is a's stop that holds it though its command lifts holds: in
// the Engine's worker, a stop made since the hand-off, which its caller
// could not name; "" for none, and wherever the crew names no holds.
func (c *Crew) StopSince(a plan.Agent) string {
	if c.Lifts == nil {
		return ""
	}
	return a.Stopped
}
