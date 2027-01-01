package cmd

// status, every declared agent and its state, read from the runtime's own
// session records (R5). It only reads.

import (
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// StatusReport is the --json form, schema 1.
type StatusReport struct {
	// dirs is the folders read under, for what reads more; hooksUnread is statusread's.
	dirs        paths.Dirs
	hooksUnread string
	// held is the starts the Engine holds for this machine (markEngine).
	held statusread.HeldReading
	// cands is the candidates the report read, which the contexts ask takes
	// again as they are, not found twice a round.
	cands []contract.Candidate
	// of is the agents the report was read of, the rest an older report's:
	// none is every agent.
	of      []string
	Schema  int           `json:"schema"`
	Project string        `json:"project"`
	Agents  []AgentStatus `json:"agents"`
	// Others are sessions running here, in the project's home or an agent's
	// folder, that no agent in the roster matches. They are listed and left
	// alone (R2).
	Others []OtherSession `json:"others"`
	// NeedsYou is how many need a person, as the count line counts them (contract.Tally).
	NeedsYou int `json:"needsYou"`
	// Elsewhere is how many sessions run on this machine outside the
	// project's folders: counted, never listed, and not the project's.
	Elsewhere int `json:"elsewhere,omitempty"`
	// Unread is each config home, source or skein-engine answer that could not be read (R5), never skipped.
	Unread []string `json:"unread,omitempty"`
	// NoList is set when a home's own list could not be read: every agent
	// its records do not speak for is unknown, and status ends failed.
	NoList string `json:"noList,omitempty"`
	// Sync is each of the project's clones whose last fetch failed, with
	// why and since when: its roster and phase are as old as the last fetch
	// that worked.
	Sync []string `json:"sync,omitempty"`
	// Unarmed is each clone whose git runs hooks from another folder than the one skein armed.
	Unarmed []string `json:"unarmed,omitempty"`
	// Tiers says that the roster names no tiers, so no train line proves a tree, and the line to add; "" elsewhere.
	Tiers string `json:"tiers,omitempty"`
	// Roster says the roster's clone is behind its origin, so what was pushed
	// to it is not what runs, or in step with a change of its own; "" when it
	// is as origin has it or can't be told.
	Roster  string `json:"roster,omitempty"`
	Notices string `json:"notices,omitempty"` // the notices to the operator not delivered, or unread; "" while they go
	NotKept string `json:"notKept,omitempty"` // that the Engine does not keep the fleet while an agent runs or is queued, and why
	RunLog  string `json:"runLog,omitempty"`  // the run-log lines held too long and why; "" while they go
	// OrcaDown says Orca is not running, so its agents can't be acted on.
	OrcaDown string `json:"orcaDown,omitempty"`
	// ForgeLimit is that GitHub's limit for the login is used up, until when skein asks nothing and how many run-log lines wait; "" while it may.
	ForgeLimit string `json:"forgeLimit,omitempty"`
	// Refused is the writes skein-database refused in the last day; "" for none.
	Refused string `json:"refused,omitempty"`
	Channel string `json:"channel,omitempty"` // that no notice reaches the operator, the machine naming no channel; "" while one does
	// Engine is whether the Engine starts at login and why it is up or down,
	// "" where none ran here.
	Engine string `json:"engine,omitempty"`
	// Worker is when the fleet's worker last finished a round and how far its history is taken in.
	statusread.Worker
	// statusBudgets is the budgets past warn_at (status_budgets.go).
	statusBudgets
}

// AgentStatus is one declared agent.
type AgentStatus struct {
	Name      string `json:"name"`
	Role      string `json:"role"`
	Team      string `json:"team,omitempty"`
	ReportsTo string `json:"reportsTo"`
	Worktree  string `json:"worktree"`
	State     string `json:"state"`
	// Why is set for unknown: what could not be read.
	Why string `json:"why,omitempty"`
	// Note is what the runtime adds: why it waits, or parked.
	Note string `json:"note,omitempty"`
	// Needs is what it needs of a person (contract.NeedFor), absent where nothing.
	Needs string `json:"needs,omitempty"`
	// Source is the runtime's reader its state came from, in R5's order:
	// hook, list or record; absent where no session spoke.
	Source string `json:"source,omitempty"`
	// Home is the config home the session runs in, by its label, and
	// Account the cswap account that home runs on now, where it is known.
	Home    string `json:"home,omitempty"`
	Account string `json:"account,omitempty"`
	// ID is a background session's short id, which claude attach takes.
	ID       string `json:"id,omitempty"`
	PID      int    `json:"pid,omitempty"`
	Session  string `json:"session,omitempty"`
	agentRun        // the roster's context, model and effort (status_columns.go)
	// Context is the context used at the session's last reply, from its transcript as the
	// view reads it, so the two say one figure: null when none is read, unread, never 0.
	Context     *int              `json:"context"`
	ContextRise *spec.ContextRise `json:"contextRise,omitempty"` // its rise over context_window, and past context_warn
	// Config is a running agent's config at its start against the roster
	// now, with the fields that changed; absent for an agent not running.
	Config *roster.Drift `json:"config,omitempty"`
	Engine *EngineAgent  `json:"engine,omitempty"` // skein-engine's row, beside State (status_engine.go)
	// Adopted is a session adopt bound that still runs where it was
	// started: none of skein's hooks are in it, so it has no ask guard and
	// no push gate until it starts through skein.
	Adopted bool             `json:"adopted,omitempty"`
	Denied  []observe.Denial `json:"denied,omitempty"` // calls each deny rule refused it today
	// several is more than one session matching it, none by anything
	// stronger than its folder: the plan starts nothing beside them.
	several bool
	// boundRuns is no record read for it while its bound process may
	// still run (plan.Observed.BoundRuns).
	boundRuns bool
	// adoptedDown is an adopted agent that does not run
	// (plan.Observed.AdoptedDown).
	adoptedDown bool
	// gone is an unknown one whose process is gone (plan.Observed.Gone).
	gone bool
	// noSession is no session record matching it, with every record read
	// (statusread.Agent.NoSession).
	noSession bool
	// ledgerDown is its state unread for the Engine being down alone
	// (statusread.Agent.LedgerDown), and rests that settleEngineless gave it
	// a state: it runs nothing, so it has no context to read.
	ledgerDown, rests bool
	// idleSince is when an idle session went idle, from its record: zero
	// when it is not idle or the record does not say.
	idleSince time.Time
	// busy is statusread's Busy, for the plan.
	busy bool
	// link is statusread's Link, which doctor names.
	link string
	// says is statusread's Says, which the worker's audit reads.
	says contract.State
	// resumed is the note naming a session resumed outside skein, kept
	// so the pane's reading, which writes the note again, keeps it.
	resumed string
	// started is the ledger's last start of an agent it read no session
	// record for, and zero otherwise: markPanes reads from its row whether
	// its pane still runs.
	started time.Time
	// began is when the process of its session record started, zero when unread.
	began time.Time
	// shown is statusread's Shown, and contextWhy why Context was not read,
	// for the agent's stored row (agentshown.go).
	shown      spec.ShownState
	contextWhy string
	pane       *spec.ShownPane // what a round's launcher said of its pane, for the row; nil on a status's own read
	limitUntil time.Time       // a limited agent's reset as its account says it now, zero where unread
}

// OtherSession is a session record no declared agent matched.
type OtherSession struct {
	PID   int    `json:"pid,omitempty"`
	Cwd   string `json:"cwd,omitempty"`
	Name  string `json:"name,omitempty"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

// StatusOptions are status's flags.
type StatusOptions struct {
	File   string
	JSON   bool
	Tree   bool
	Others bool
	// Team is the one team whose agents are said, "" for every agent.
	Team string
	// Fleet is fleet show's reading: at rest it is one line and the start.
	Fleet bool
	// Plain is one agent a line and no tree, for a script.
	Plain bool
	// AllFleets is every registered fleet's agents (allFleets), not File's.
	AllFleets bool
	// Above is the rows printed before the report (AnswerFirst), which the
	// tree leaves free.
	Above int
	// Format is the --json shape.
	Format string
}

// Status reads the roster and Claude's records and prints each agent's state.
func Status(d paths.Dirs, o StatusOptions) int {
	if o.Format != "" && o.Format != FormatSkein {
		return statusFormatted(o)
	}
	o.JSON = o.JSON || o.Format == FormatSkein
	if o.AllFleets {
		return allFleets(d, o)
	}
	r, line, resting, code := readSaid(context.Background(), d, o) //nolint:forbidigo // the command has no context of its own, as on main (the line only takes the run's Dirs)
	if code != 0 {
		return code
	}
	if o.JSON {
		if code := printJSON(r); code != 0 || r.NoList == "" {
			return code
		}
		return ending.Code(ending.Failed)
	}
	return sayStatus(d, r, o, line, resting)
}

// readSaid is the report o asks for as status says it, each agent marked with
// what it needs, with the line said first and whether the Engine rests.
func readSaid(ctx context.Context, d paths.Dirs, o StatusOptions) (r StatusReport, line []string, resting bool, code int) {
	if o.Team != "" {
		f, code := load(d, o.File) //nolint:contextcheck // reads the roster file, as readStatusKept's same call does
		if f == nil {
			return r, nil, false, code
		}
		if why := noTeam(f, o.Team); why != "" {
			return r, nil, false, ending.As(ending.Usage, ui.End(ui.Refused(why)))
		}
	}
	r, line, code = readStatusKept(ctx, d, o.File)
	if code != 0 {
		return r, line, false, code
	}
	if o.Team != "" {
		r.Agents = slices.DeleteFunc(r.Agents, func(a AgentStatus) bool { return a.Team != o.Team })
	}
	r.settleEngineless(r.everRan(ctx, d))
	r.markNeeds(d) // before quietEngine takes out what says the Engine is down
	return r, line, r.quietEngine(), 0
}

// sayStatus says r as a person reads it, or under o.Plain as a script does, and
// is the exit code.
func sayStatus(d paths.Dirs, r StatusReport, o StatusOptions, line []string, resting bool) int {
	if o.Plain {
		return printPlain(r, o.AllFleets)
	}
	if o.Fleet && r.NoList == "" && atRest(contract.Tally(seenOf(d, r.Project, r.Agents), false)) {
		printEach(con.Note, "", oldReading(r, line)) // status_resting.go
		con.Log("%s", restingFleet(r.Project, r.Agents))
		printRestNotes(r.Agents)
		underAgents(r, o)()
		return endStatus(context.Background(), d, r.needsEngine(), r.NoList, "") //nolint:forbidigo // as below
	}
	first, last := func() { printEach(con.Note, "", line) }, underAgents(r, o)
	first()
	if o.Tree { // the tree is the formation alone
		printTree(r, o.Above+printedRows(first)+printedRows(last))
	} else {
		for _, a := range r.Agents {
			printAgent("", a)
		}
		printMachine(d, r.Project, resting) // status_forge.go
	}
	last()
	return endStatus(context.Background(), d, r.needsEngine(), r.NoList, "claude's session list is unread. ") //nolint:forbidigo // as Status's read (status_down.go)
}

// restingFleet is a fleet with nothing running, counted, and the line that
// starts it.
func restingFleet(project string, agents []AgentStatus) string {
	teams := map[string]bool{}
	for _, a := range agents {
		if a.Team != "" {
			teams[a.Team] = true
		}
	}
	in := ""
	if len(teams) > 0 {
		in = " in " + plural(len(teams), "team", "teams")
	}
	return plural(len(agents), "agent", "agents") + in + ". Start them: " + con.Action(names.Tool+" "+names.Up+" "+project)
}

// runtimeWithin is how long status waits for the runtime to say its version,
// a line it leaves out where that is unread.
const runtimeWithin = 500 * time.Millisecond

// underAgents prints what r says under its agents. What it reads of the
// machine it reads once, here, so the tree can count its rows before it prints.
func underAgents(r StatusReport, o StatusOptions) func() {
	ctx, cancel := context.WithTimeout(context.Background(), runtimeWithin) //nolint:forbidigo // as ReadStatus: the command has no context of its own
	defer cancel()
	drift := statusread.RuntimeDrift(ctx)
	return func() {
		printWarnings(r, drift) // status_budgets.go
		printEach(con.Note, "last round ", slices.DeleteFunc([]string{r.LastRound}, func(s string) bool { return s == "" }))
		printEach(con.Note, "", r.CostLine())
		printEach(con.Attn, "", r.FailingLine(engine.RoundsKept))
		printEach(con.Attn, "", r.HeldLine(r.Project, upLine()))
		printEach(con.Note, "", r.Running())
		if r.Engine != "" {
			printEach(con.Note, "the Engine: ", []string{r.Engine})
		}
		printStrangers(r, o)
	}
}

// ReadStatus is the report read live, every config home's sessions under d.
// The agents' bindings and held notes are each read in one list, as the
// report's are (gatherFleet), not one call an agent.
func ReadStatus(ctx context.Context, d paths.Dirs, file string) (StatusReport, int) {
	f, code := load(d, file)
	if f == nil {
		return StatusReport{}, code
	}
	ctx = bound.Cached(ctx, d, f.Project)
	defer inbox.ReadOnce(d, f.Project)()
	loop.SeedFromKept(ctx, d, f.Project)
	r, _, code := statusRead{dirs: d}.readStatus(ctx, f)
	if code == 0 {
		markDrift(ctx, f, &r)
		markPanes(ctx, f, &r)
		markOrca(ctx, d, f, &r)
		markHeldStarts(&r)
		observe.MarkQueued(d, f.Project, r.Agents, queuedRow)
		markAsked(f, &r)
		r.Unread = append(r.Unread, observe.MarkDenied(d, f.Project, fleetNow(), r.Agents, func(a *AgentStatus) (string, *[]observe.Denial) { return a.Name, &a.Denied })...)
		r.Unarmed = lifecycle.PointsOffWired(ctx, f.ClonesIn(d))
		r.Worker, r.Unread = statusread.WorkerOf(d, f.Project, r.Unread)
		markWorkerCost(ctx, d.State, f.Project, &r)
		markBudgets(ctx, d, f.Path(), &r)
	}
	return r, code
}
