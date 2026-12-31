// Package plan is the reconcile: the roster against what runs, and the
// actions that close the gap, each with its reason. Make is read-only and the
// same for up's dry run and up, so what is applied is what was shown
// (R1). Apply does it.
//
// The queue is the plan's held-back starts, in order: priority, then who
// queued first (the ledger), then roster order. A child waits for
// its parent to be at its prompt whatever its priority. A head of the
// queue held by the machine or the project being full holds everything
// behind it, so a stream of small starts never starves a large one; a
// head held by its own team's share, its kind's max, the phase or its
// account holds only itself.
package plan

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// The actions.
const (
	Start   = "start"   // declared, not running: a fresh session
	Resume  = "resume"  // its process ended badly: resume its conversation
	Restart = "restart" // a dead pane is closed, then a resume or a start
	Leave   = "leave"   // running, or not this plan's to start
	Queued  = "queued"  // held back by a guard, in the queue
	Wait    = "wait"    // held back by the tree: its parent is not at its prompt
	Refused = "refused" // not started: what runs could not be read for it (R4)
	// Clone makes a repo's main clone where it is missing, ahead of the
	// first start that needs it.
	Clone = "clone"
	// Worktree makes an agent's folder before its start, the step ahead of it:
	// its launcher's own workspace, or a git worktree.
	Worktree = "worktree"
	// Include copies the ignored files .worktreeinclude names into an
	// agent's folder, after it is made.
	Include = "include"
	// Arm arms a main clone with its repo's hooks from origin's default
	// branch, after the clone and before the folders made from it.
	Arm = "arm"
	// Blocked is a start that cannot go for what its folder needs, with
	// nothing written: a path skein does not own, a main clone that is not
	// one.
	Blocked = "blocked"
	// Sleep stands down an idle agent past its idle_timeout: asks
	// it, and holds it asleep, then closes it once it has settled clean and
	// pushed (R3). It is also the close of an agent a stop holds down whose
	// close was refused, once it has settled again since (#139).
	Sleep = "sleep"
	// Park closes an agent idle at its prompt to make room for a start that
	// waits (#125): no stand-down, its worktree and conversation kept,
	// held parked until a start or a note resumes it (room.go).
	Park = "park"
	// Relink types the line that links a running session to Remote Control
	// again (spec.RemoteControlCommand) after its home's account moved, and
	// watches for the link (relink.go).
	Relink = "relink"
)

// An Agent is one roster agent, or one instance of a kind, as the plan
// sees it.
type Agent struct {
	Name, Kind, Team, Parent string
	// Index is its place in the roster, the queue's last tiebreak.
	Index     int
	Effective domainroster.Effective
	// OnDemand is an agent only skein start starts, or a note held for it
	// wakes.
	OnDemand bool
	// WithYou is why the operator has focused on this agent now ("with you
	// since 10:52Z until 11:22Z"), "" when they have not: its
	// idle stand-down and its park for room are held while it is set.
	WithYou string
	// WithYouUntil is when that focus lapses, zero where it is not known.
	WithYouUntil time.Time
	// Asleep is an agent an idle stand-down holds (the holds table):
	// asked, or down. Down, it is on-demand: start NAME wakes it.
	Asleep bool
	// AsleepAt is when the stand-down was asked, where Asleep is set.
	AsleepAt time.Time
	// Named is an agent skein start NAME was asked for: a person or a lead
	// naming it is the go, as a note held for it is (#128).
	Named bool
	// Parked is an agent a park closed at its prompt, with no stand-down
	// (the holds table): down, it is on-demand, and its next start
	// resumes its conversation.
	Parked bool
	// Relinking is an agent parked to be linked to Remote Control again
	// under its full name (RelinkHold): down, the next round resumes it,
	// on-demand or not.
	Relinking bool
	// Adopted is an agent whose binding adopt wrote: it belongs to whoever
	// adopted it, so only skein start starts or resumes it, as it does an
	// on-demand one, never a plan's round.
	Adopted bool
	// Held is how many notes wait in its inbox, not yet delivered: an
	// on-demand agent not running with one is woken. HeldUnread is
	// why the inbox could not be read, which wakes nothing.
	Held       int
	HeldUnread string
	// Stopped is why a stop holds it down (the holds table): the plan
	// leaves it until up or start releases it. "" for no hold.
	Stopped string
	// Releases is a hold that the command this plan is for lifts before it
	// acts: up releases every stop, so its dry run counts the agent
	// as one to start, with Stopped as the note (#341). The watch lifts
	// nothing, so its agents leave Releases false and are left.
	Releases bool
	// Instance is a throwaway of its kind (skein run), and Run the one this
	// plan is asked to start; another instance not running is done.
	Instance, Run bool
	// Why is a run's reason, its task.
	Why string
	// Restarting is an agent stood down to take new config, started again
	// at once: it keeps its place, and the tree's order, which is for
	// bringing a fleet up, does not hold it behind a parent new to it.
	Restarting bool
	// Fresh is a start asked to be fresh, `skein start --fresh`, or a config
	// change that takes a fresh session: one of the rule's reasons for it
	// (#126).
	Fresh bool
	// PastLimit is this command's --past-limit for the start. Nothing
	// stores it: every plan is asked again.
	PastLimit bool
	// Account is the account a command chose for this agent in place of the
	// roster's pin: a label or auto, from this command's --account, from a
	// queue line that kept it, or from the binding of a session a command
	// started (AccountBound). "" leaves the roster's pin.
	Account string
	// AccountBy is spec.AccountByCommand while Account is set, else "".
	AccountBy string
	// AccountBound is an Account read from the binding, not asked for now.
	AccountBound bool
	// AccountAsked is an Account this command's --account gave.
	AccountAsked bool
}

// Names is each of agents' names, in their order.
func Names(agents []Agent) []string {
	all := make([]string, 0, len(agents))
	for _, a := range agents {
		all = append(all, a.Name)
	}
	return all
}

// Named is the last of agents called name, or the zero Agent when none is.
func Named(agents []Agent, name string) Agent {
	var a Agent
	for _, ag := range agents {
		if ag.Name == name {
			a = ag
		}
	}
	return a
}

// Asked is the account a queue or wait line keeps for the start: the one a
// command gave, not the one read from a binding.
func (a Agent) Asked() string {
	if a.AccountBound {
		return ""
	}
	return a.Account
}

// OnAccount is a put on acct by a command's --account, "" for none.
func (a Agent) OnAccount(acct string) Agent {
	if acct != "" {
		a.Account, a.AccountBy, a.AccountBound, a.AccountAsked = acct, spec.AccountByCommand, false, true
	}
	return a
}

// QueuedOn is a on the account its queued start was asked for with, for the
// start that runs it.
func (a Agent) QueuedOn(acct string) Agent {
	a.Account, a.AccountBy, a.AccountBound = acct, spec.AccountByCommand, false
	return a
}

// HeldIdle is whether a launcher holds the session and it is idle.
func (o Observed) HeldIdle() bool { return o.Held && o.State == statecontract.Idle }

// HeldUnread is whether a launcher holds a session whose state is unknown.
func (o Observed) HeldUnread() bool { return o.Held && o.State == statecontract.Unknown }

// Pin is the account the agent's next start is pinned to: a command's, else
// the roster's.
func (a Agent) Pin() string {
	if a.Account != "" {
		return a.Account
	}
	return a.Effective.Account
}

// Observed is what runs for one agent.
type Observed struct {
	// Held is a live session the launcher holds.
	Held   bool
	Handle spec.Handle
	// Dead is a session the launcher still holds whose process ended,
	// with its exit status where the launcher kept it.
	Dead bool
	Exit *int
	// Kept is the launcher's own word for what it keeps of a dead session
	// (spec.LauncherCaps.Kept), its pane or its terminal; "" says session.
	// A restart's reason names it.
	Kept string
	// Closed is a dead session whose pane the log says was closed already,
	// with no start since: the close is not planned again (#417).
	Closed bool
	State  statecontract.State
	Why    string
	// Session is the conversation a resume picks up: the binding's, or
	// the id skein minted at the last start.
	Session string
	// SessionUnread is why the id skein minted at the last start could
	// not be read, where no binding names a session: "" where it was read
	// or none was minted. A start is then refused, never fresh, so the
	// conversation it would resume is not dropped.
	SessionUnread string
	// Transcript is the file a resume names instead of Session's id, for
	// a session adopt --closed bound: "" resumes by id.
	Transcript string
	// Home is the label of the home the binding says the session ran in,
	// "" when unread (a schema 1 binding), and BoundTranscript the file it
	// names. InHome says whether the session's transcript is under the home
	// of that label (a linked projects/ counts); nil is unread. The three
	// are what the account rule reads.
	Home            string
	BoundTranscript string
	// Account is the label of the account the binding says the session ran
	// on at its start, "" when unread: what account_dialog compares with
	// the account a start would run on.
	Account string
	// RanOn is the account its start's own ledger line names, which is there
	// before a binding is, "" for a line that names none. Relinked is the
	// account a relink last linked its run to Remote Control on since that
	// start, "" for none: a run is linked on Relinked where set, else on
	// RanOn, else on Account.
	RanOn, Relinked string
	// UnlinkedOn is the account the last tries to link it saw no link on,
	// Unlinks how many there were since its start or its last link, and
	// UnlinkWhy the last one's reason.
	UnlinkedOn string
	Unlinks    int
	UnlinkWhy  string
	// Version is the runtime's of its session, "" where its record was not
	// read.
	Version string
	// RemoteLink is the id of its session's Remote Control link, "" for none
	// and, with Version, where its record was not read.
	RemoteLink string
	InHome     func(home string) spec.Tri `json:"-"`
	// BoundSize is the transcript's size in bytes, 0 when it was not found
	// or not looked for: a move says it when it is known.
	BoundSize func() int64 `json:"-"`
	// RanAt is when the log last started, resumed or adopted it, zero when
	// its last line is anything else (a close, a park, a sleep): a run that
	// no line of skein's ended. EndSeen is whether the spool holds a
	// session.end of it since RanAt: Yes is an exit or a kill the runtime
	// saw, No a process that vanished with no word, Unread (R5) is neither.
	RanAt   time.Time
	EndSeen spec.Tri
	// Unended is when each of its last runs began, back to one skein
	// ended (ledger.Unended): the restart bound counts them.
	Unended []time.Time
	// Busy is a session of it whose own record says busy, whatever the hook
	// events say: it is never parked to make room.
	Busy bool `json:"busy,omitempty"`
	// Conversation is whether Session's transcript is there to resume:
	// only No starts it fresh, and Unread resumes (R5).
	Conversation spec.Tri
	// Adopted is a session adopt bound, running where it was started and
	// held by no launcher of skein's: its state is Claude's own, so it is
	// at its prompt as a held one is, and it runs without skein's hooks.
	Adopted bool
	// Several is more than one session matching the agent by its folder,
	// none by anything stronger: any of them may be it.
	Several bool
	// BoundRuns is an agent no session record was read for whose bound
	// process may still run: its binding's pid, started when the binding
	// says. It is not stopped, whatever else was read (R5).
	BoundRuns bool
	// Gone is an agent whose state is unknown for how its last session
	// ended alone: its process is gone, so it runs nothing.
	Gone bool
	// Launching is an agent whose start is in flight in the Engine's
	// worker, claimed in the fleet's turn, whose launch no session of the
	// launcher holds yet: it counts as one that runs, and nothing starts
	// it again until its start has landed or failed.
	Launching bool `json:"launching,omitempty"`
	// AdoptedDown is an adopted agent that does not run: status reads it
	// exited, its person's to end, and its start resumes its conversation
	// as adopt promised.
	AdoptedDown bool
	// Limited is an agent whose last turn the account's usage limit ended:
	// idle until the reset, and not asked to stand down, since its turn
	// would end on the limit again.
	Limited bool
	// IdleSince is when its session went idle, from Claude's own record:
	// zero when it is not idle or that could not be read, which never
	// sleeps it (R5).
	IdleSince time.Time
	// Job is why an agent at its prompt is not idle for a skein job: it holds
	// or waits for a slot, or whether it does could not be read (R5). "" for
	// none. JobEnded is when its last one let its slot go, zero for never.
	Job      string    `json:"job,omitempty"`
	JobEnded time.Time `json:"job_ended,omitzero"`
	// Settled is an agent asked to stand down that has done it: at its
	// prompt with the request delivered. StoodDownRefused is one whose
	// last stand-down was refused over unsaved work since it went idle: it
	// is not asked again until it has worked since (R3). Refusal is one
	// whose request a stop refused to close over unsaved work at all: the
	// stop has ended, and the close is the plan's once it settles again.
	Settled, StoodDownRefused, Refusal bool
	// Ended is how its last run ended, for the rule that decides a resume
	// or a fresh start: EndedOwn, EndedAsked, or "" where skein has no
	// record of it ending (a crash resumes). Cleared is a binding whose
	// last SessionStart was a /clear, which minted a new session.
	Ended   string
	Cleared bool
	// Live is the work an on-demand agent that is down still holds, in
	// words: what its folder holds unsaved. "" is none, or none read, which
	// restarts nothing; LiveUnread is why its folder was not read (R5).
	Live, LiveUnread string
	// Holding are the live processes whose session records name Session,
	// the agent's own (OwnPID, its binding's) among them: more than one is
	// a hand-run resume of its conversation (#315). HoldersUnread is why
	// they could not be read.
	Holding       []statecontract.Holder
	OwnPID        int
	OwnStart      string // when OwnPID started, as its binding records it
	HoldersUnread string
}

// GuardsOff and GuardsOn are what plan, status and doctor say of an adopted
// session that runs outside skein's launcher. Claude reads hooks and
// plugins as a session starts, and skein's come in on its command line, so
// skein can't add them to a session that runs.
const (
	GuardsOff = "guards off (imported, runs outside skein)"
	GuardsOn  = "restart through skein to turn them on"
)

// AdoptedDown is what plan and status say of an adopted agent that does not
// run: its person ended it, or it ended, and it is theirs.
const AdoptedDown = "imported, not running: left to whoever imported it; skein agent start starts it"

// A World is everything Make reads.
type World struct {
	Project string
	Agents  []Agent
	// Observed is by agent name. An agent missing from it runs nothing.
	Observed map[string]Observed
	// Fleet is what runs now, counted for the guards.
	Fleet contract.Fleet
	// Since is when each agent first queued in its current wait.
	Since map[string]time.Time
	// Unread is why what runs could not be read: the plan is unread, and
	// nothing starts (R4, R5).
	Unread string
	// NoList is why Claude's own session list could not be read. What the
	// launcher holds is left, its state unread, and every start is refused:
	// a session missing from the records may still run (R4, R5).
	NoList string
	// NoLedger is why the ledger could not be read. It says who a person
	// stopped and what waits, so every start is refused (R4, R5).
	NoLedger string
	// LedgerLater is a dry run of what starts the Engine, which keeps
	// the ledger: each start waits to be checked once it answers, neither
	// refused for the ledger nor passed (R1, R4).
	LedgerLater bool
	// Boot is when the machine booted, zero when it could not be read, and
	// BootUnread says why: the plan then reads no process as a crash (R9).
	Boot       time.Time
	BootUnread string
	// Sweep is the roster's [sweep] restart: whether a round starts again
	// an on-demand agent that went down with live work, and the least time
	// since its last start before it does.
	Sweep Sweep
	// Context is the context size at agent's last reply, in tokens, asked
	// only of an agent about to resume: nil, or false for one that can't be
	// read, never reads it past resume_max (R5).
	Context func(agent string) (int64, bool)
	// Pick is the account a start pinned to pin runs on (account.Match),
	// asked once per agent per round. nil picks none: the actions carry no
	// account, and the account guard is told so.
	Pick func(pin string) (spec.Account, error)
	// NoRelink is machine.toml's [accounts] relink = false: no running
	// session is relinked after a switch of account.
	NoRelink bool
	// MovesApproved is machine.toml's [accounts] approve_moves: a person
	// allowed a conversation to go on under another account of the machine.
	MovesApproved bool
	// Rounds is a plan another round follows by itself, the Engine's
	// worker's: what one round parks, the next resumes.
	Rounds bool
	// Only is the agents this plan acts on, nil for every one. What runs of
	// the others counts in Fleet and holds a parent up; they have no action,
	// so none of them takes room, a place in the queue or a park.
	Only func(agent string) bool
}

// An Action is one line of the plan.
type Action struct {
	Do     string `json:"do"`
	Agent  string `json:"agent"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	// Finding is the id of the access finding a blocked start is held back
	// by, whose line is Reason: the plan prints the line once and points
	// each start to it. "" for any other block.
	Finding string `json:"finding,omitempty"`
	// Then is what a restart does after the close: start or resume.
	Then string `json:"then,omitempty"`
	// Bounded is an agent the restart bound holds: its lead is told once.
	Bounded bool `json:"bounded,omitempty"`
	// Dialog is the runtime dialog this start launches into, which skein knows
	// of before it does (account_dialog = report): Apply tells the agent's lead
	// as it launches, naming the agent and its kind. "" for none.
	Dialog string `json:"dialog,omitempty"`
	// Dispatch is a start for a note held for the agent (a dispatch): the
	// note is the go, so no parent gate holds it, and its lead is told once
	// without being woken (#128). The parent gate is a roster's first boot.
	Dispatch bool `json:"dispatch,omitempty"`
	// Relinks is a park made to link the agent to Remote Control again under
	// its full name: the next round resumes it.
	Relinks bool `json:"relinks,omitempty"`
	// nameDue is when an agent left for being idle too short a time may be
	// parked for its link's name, zero for none.
	nameDue time.Time
	// Fresh is a queued or waiting start asked for with --fresh, which it
	// keeps until it starts: the queue line names it, and the run
	// log's line carries it to the start that runs it.
	Fresh bool `json:"fresh,omitempty"`
	// PastLimit is an admitted start the account guard let through because
	// of --past-limit, which its ledger line records.
	PastLimit bool `json:"past_limit,omitempty"`
	// AccountPin is the account a command asked this start to run on, which
	// a queue or wait line keeps until it starts.
	AccountPin string `json:"account_pin,omitempty"`
	// Position is the place in the queue, from 1, for queued and wait.
	Position int `json:"position,omitempty"`
	// Guard is which guard held it, and Code its exit: failed unread,
	// refused held. A refused action is failed and names no guard.
	Guard string     `json:"guard,omitempty"`
	Code  int        `json:"code,omitempty"`
	Until *time.Time `json:"until,omitempty"`
	Since *time.Time `json:"since,omitempty"`
	// Verdicts are every guard's answer, for --json and a person asking why.
	Verdicts []contract.Verdict `json:"verdicts,omitempty"`
	// Bytes is the memory an admitted start is taken to need.
	Bytes int64 `json:"bytes,omitempty"`
	// Home and Account are where a start runs, by label, "" where unread
	// (R5); HomeUnread is why no home is chosen. Make leaves them to the
	// caller, which prints them from Acct and AcctErr: the account Make
	// picked from World.Pick, or why it could not, the one choice the
	// guard and the plan line both read.
	Home       string       `json:"home,omitempty"`
	Account    string       `json:"account,omitempty"`
	HomeUnread string       `json:"home_unread,omitempty"`
	Acct       spec.Account `json:"-"`
	AcctErr    error        `json:"-"`
	// Workspace is the folder a worktree action makes, and Clone the main
	// clone a clone action makes. Make leaves both to the caller, which
	// reads git.
	Workspace *workspace.Workspace `json:"workspace,omitempty"`
	Clone     *workspace.Clone     `json:"clone,omitempty"`
	Include   *workspace.Include   `json:"include,omitempty"`
	Arm       *workspace.Arm       `json:"arm,omitempty"`
	// Setup is the repo's setup step a start runs beside its session, at
	// the start that makes its worktree; its words end the reason.
	Setup *workspace.Setup `json:"setup,omitempty"`
}

// LeavesDown is the reason's words for a sleep that changes nothing: the
// agent's process is gone already, and the plan only closes its pane.
const LeavesDown = "its process exited: closes its pane, which ends nothing, and leaves it off"

// Down is whether the action is such a sleep: a state the plan finds again
// each round, not something it does (#240).
func (a Action) Down() bool { return a.Do == Sleep && strings.Contains(a.Reason, LeavesDown) }

// Prepares is a step ahead of a start that makes what it needs: its clone,
// its clone's hooks, its folder, its ignored files.
func (a Action) Prepares() bool {
	return a.Do == Clone || a.Do == Arm || a.Do == Worktree || a.Do == Include
}

// Starts is whether the action starts something.
func (a Action) Starts() bool { return a.Do == Start || a.Do == Resume || a.Do == Restart }

// A Plan is one round.
type Plan struct {
	Schema  int      `json:"schema"`
	Project string   `json:"project"`
	Actions []Action `json:"actions"`
	Unread  string   `json:"unread,omitempty"`
	// NoList is World.NoList: the plan was made with Claude's list unread.
	NoList string `json:"noList,omitempty"`
	// Warnings are what the plan does not hold back and a person should
	// know before it runs: a child whose parent's messages Claude will hold
	// (Inbound). Make leaves them to the caller.
	Warnings []string `json:"warnings,omitempty"`
	// Notes are what is true of the roster and no person need act on: what a
	// runtime is not known to do whole. Make leaves them to the caller.
	Notes []string `json:"notes,omitempty"`
	// Changes are the keys of each running agent's config that differ from
	// what its start recorded (ConfigChanges). Make leaves them to the caller.
	Changes []KeyChange `json:"changes,omitempty"`
	// due is when a rule on a clock comes due with nothing else happening,
	// each with why: an idle agent parkable for a start that waits on room,
	// a restart that restart_after or the restart gap holds back.
	due []Due
}

// A Due is a time a rule comes due on its own, for which agent, and the
// round's why then. Rule is one of spec's clocked rules.
type Due struct {
	Agent string
	Rule  string
	At    time.Time
	Why   string
}

// Schema is the plan's --json shape.
const Schema = 1

// Drift is whether what runs differs from the roster: anything to start,
// held back or to stand down idle, or a running agent's changed key.
func (p Plan) Drift() bool {
	if len(p.Changes) > 0 {
		return true
	}
	for _, a := range p.Actions {
		if a.Starts() || a.Do == Queued || a.Do == Wait || a.Do == Sleep || a.Do == Park || a.Do == Relink {
			return true
		}
	}
	return false
}

// Blind is whether the plan was made with Claude's list unread, so every
// start was refused: plan and up end failed.
func (p Plan) Blind() bool { return p.NoList != "" }

// Count is how many actions do what.
func (p Plan) Count(do ...string) int {
	n := 0
	for _, a := range p.Actions {
		if slices.Contains(do, a.Do) {
			n++
		}
	}
	return n
}

// Findings are the first blocked start of each access finding in p, in the
// plan's order: one line for each finding, however many starts it holds back.
func (p Plan) Findings() []Action {
	var out []Action
	for _, a := range p.Actions {
		if a.Do == Blocked && a.Finding != "" && !slices.ContainsFunc(out, func(b Action) bool { return b.Finding == a.Finding }) {
			out = append(out, a)
		}
	}
	return out
}

// Next is the earliest time a held start lifts on its own: an account's
// reset, for the watch's timer.
func (p Plan) Next() *time.Time {
	var next *time.Time
	for _, a := range p.Actions {
		if a.Until != nil && (next == nil || a.Until.Before(*next)) {
			next = a.Until
		}
	}
	return next
}

// Waits is what a later round would do for an agent with nothing else
// happening, "" for nothing: a start of p's, one that waits, or an agent
// down that comes back when its time does. One the restart bound holds
// waits for a person, and so for no round.
func (p Plan) Waits() string {
	for _, a := range p.Actions {
		if a.Starts() || a.Do == Queued || a.Do == Wait {
			return a.Agent + " is to " + cmp.Or(a.Then, "start")
		}
	}
	if len(p.due) > 0 {
		return p.due[0].Why
	}
	return ""
}

// atPrompt is whether a parent's session is past its brief: running and
// not starting. Unknown is not at its prompt (R5).
func atPrompt(o Observed) bool {
	return (o.Held || o.Adopted) && (o.State == statecontract.Idle || o.State == statecontract.Working || o.State == statecontract.WaitingOnYou)
}

// Make is the plan for w: every agent's action, the queue in order.
func Make(ctx context.Context, w World, guards *contract.Registry, now time.Time) Plan {
	p := Plan{Schema: Schema, Project: w.Project, Actions: []Action{}}
	if w.Unread != "" {
		p.Unread = w.Unread
		return p
	}
	p.NoList = w.NoList
	byName := map[string]Agent{}
	for _, a := range w.Agents {
		byName[a.Name] = a
	}
	pick := picker(w, byName)
	cands := p.sorted(w, now)
	since := func(name string) time.Time {
		if t, ok := w.Since[name]; ok {
			return t
		}
		return now
	}
	order(cands, byName, since)
	fleet := cloneFleet(w.Fleet)
	blocked, pos := "", 0
	for _, act := range cands {
		a := byName[act.Agent]
		if t, ok := w.Since[a.Name]; ok {
			act.Since = &t
		}
		act.AccountPin = a.Asked()
		act.Dialog = dialogAhead(w, a, act)
		act.Dispatch = act.Dispatch || a.Named && act.Starts()
		if parent, ok := byName[a.Parent]; ok && !a.Restarting && !a.Relinking && !act.Dispatch && !atPrompt(w.Observed[parent.Name]) {
			pos++
			act.Do, act.Position, act.Code, act.Fresh = Wait, pos, ending.Code(ending.Refused), a.Fresh
			act.Reason = behindParent + parent.Name + atItsPrompt
			p.Actions = append(p.Actions, act)
			continue
		}
		if blocked != "" {
			pos++
			act.Do, act.Position, act.Code, act.Guard, act.Fresh = Queued, pos, ending.Code(ending.Refused), "queue", a.Fresh
			act.Reason = "behind " + blocked + ", which does not fit yet (no backfill)"
			p.Actions = append(p.Actions, act)
			continue
		}
		s := startOf(w, a, act, &fleet, pick(a.Name))
		first, all := contract.Check(ctx, guards, s)
		act.Verdicts = all
		bytes := mostBytes(all)
		if first != nil {
			pos++
			act.Do, act.Position, act.Code, act.Guard, act.Until = Queued, pos, first.Code(), first.Guard, first.Until
			act.Then, act.Fresh = "", a.Fresh
			act.Reason = first.Reason
			if spec.GuardRoom(first.Guard) {
				blocked = a.Name
			}
			p.Actions = append(p.Actions, act)
			continue
		}
		act.Bytes = bytes
		act.PastLimit = lifted(all)
		fleet.Admit(s, bytes)
		p.Actions = append(p.Actions, act)
	}
	keep(&p, w, byName)
	if w.NoList == "" {
		room(&p, w, byName, now)
		relinksFit(ctx, &p, w, byName, guards, pick)
		sleepsDue(&p, w, byName, now)
		focusesDue(&p, w, now)
	}
	carryAccounts(&p, w, pick)
	return p
}

// sorted puts each agent's action that is no start into p, in roster order,
// and returns the starts left to check against the guards. Without the session
// list or the ledger a start is refused, or waits for the Engine, here.
func (p *Plan) sorted(w World, now time.Time) []Action {
	var cands []Action
	for _, a := range w.Agents {
		if w.Only != nil && !w.Only(a.Name) {
			continue
		}
		act, ok, revival := classify(w, a, w.Observed[a.Name], now)
		act, gapEnds := w.bound(act, a, w.Observed[a.Name], now)
		if !revival.IsZero() {
			p.due = append(p.due, Due{Agent: a.Name, Rule: spec.ClockRestart, At: revival, Why: a.Name + " reaches restart_after, down with live work"})
		}
		if !gapEnds.IsZero() {
			p.due = append(p.due, Due{Agent: a.Name, Rule: spec.ClockRestartGap, At: gapEnds, Why: a.Name + "'s restart gap ends"})
		}
		if !act.nameDue.IsZero() {
			p.due = append(p.due, Due{Agent: a.Name, Rule: spec.ClockPark, At: act.nameDue, Why: a.Name + " has been idle long enough to be linked under its full name"})
		}
		switch {
		case !ok:
		case w.NoList != "" && (act.Do == Leave || act.Do == Sleep || act.Do == Park || act.Do == Relink) && w.Observed[a.Name].Held:
			// Without the list, idle is the records' word alone: nothing
			// is stood down on it (R5).
			act.Do = Leave
			act.Reason = "held by the launcher; its state is unread: " + w.NoList
			p.Actions = append(p.Actions, act)
		case w.NoList != "" && act.Starts():
			act.Do, act.Then, act.Code = Refused, "", ending.Code(ending.Failed)
			act.Reason = "claude's session list is unread: " + w.NoList
			p.Actions = append(p.Actions, act)
		case w.NoLedger != "" && act.Starts() && w.LedgerLater:
			act.Do, act.Then, act.Code = Wait, "", ending.Code(ending.Refused)
			act.Reason = "its start is checked once the Engine answers, which this command starts first"
			p.Actions = append(p.Actions, act)
		case w.NoLedger != "" && act.Starts():
			act.Do, act.Then, act.Code = Refused, "", ending.Code(ending.Failed)
			act.Reason = "the history is unread: " + w.NoLedger
			p.Actions = append(p.Actions, act)
		case act.Starts() && act.Do != Resume && w.Observed[a.Name].SessionUnread != "" && !a.Fresh:
			act.Do, act.Then, act.Code = Refused, "", ending.Code(ending.Failed)
			act.Reason = "its last session is unread, so it is not started fresh: " + w.Observed[a.Name].SessionUnread
			p.Actions = append(p.Actions, act)
		case act.Starts():
			cands = append(cands, act)
		default:
			p.Actions = append(p.Actions, act)
		}
	}
	return cands
}

// startOf is a's start, act, as the guards read it against fleet as counted
// so far, on the account x picked.
func startOf(w World, a Agent, act Action, fleet *contract.Fleet, x picked) contract.Start {
	s := contract.Start{Project: w.Project, Agent: a.Name, Account: a.Pin(), Resume: act.Then == Resume || act.Do == Resume,
		Kind: a.Kind, Team: a.Team, KindMax: a.Effective.Limits.KindMax, Model: a.Effective.Model, Fleet: fleet, PastLimit: a.PastLimit}
	s.Acct, s.PickErr = x.acct, x.err
	s.Session, s.Holders, s.HoldersUnread = holdersOf(w.Observed[a.Name], s.Resume)
	return s
}

// mostBytes is the most memory any verdict in all says the start takes.
func mostBytes(all []contract.Verdict) int64 {
	var bytes int64
	for _, v := range all {
		bytes = max(bytes, v.Bytes)
	}
	return bytes
}

// lifted is whether --past-limit let a guard's refusal through.
func lifted(all []contract.Verdict) bool {
	for _, v := range all {
		if v.PastLimit {
			return true
		}
	}
	return false
}

// picked is the account chosen for an agent, or why none could be.
type picked struct {
	acct spec.Account
	err  error
}

// picker asks w.Pick once per agent, for the round Make plans, and gives
// the same answer after: the guard and the plan line read one choice.
func picker(w World, byName map[string]Agent) func(name string) picked {
	got := map[string]picked{}
	return func(name string) picked {
		x, ok := got[name]
		if !ok && w.Pick != nil {
			x.acct, x.err = w.Pick(byName[name].Pin())
			got[name] = x
		}
		return x
	}
}

// carryAccounts puts each action that starts something on its agent's
// chosen account, for the caller that prints and acts on it.
func carryAccounts(p *Plan, w World, pick func(string) picked) {
	for i, a := range p.Actions {
		if w.Pick == nil || a.Do == Leave || a.Do == Sleep || a.Do == Park {
			continue
		}
		x := pick(a.Agent)
		p.Actions[i].Acct, p.Actions[i].AcctErr = x.acct, x.err
	}
}

// classify is a's action before the guards: leave what runs, restart a
// dead pane, start what is declared and missing. false is an instance
// that ran and is done. revival is when a down on-demand agent with live
// work, left down this round only for restart_after, starts again: zero
// where no clock of [sweep] restart holds it.
func classify(w World, a Agent, o Observed, now time.Time) (act Action, ok bool, revival time.Time) { //nolint:gocognit,gocyclo // its switch is as on main; the signature only hands back the revival's time
	act = Action{Agent: a.Name, Kind: a.Kind}
	// revives is revivalAt's now, keeping its time where it is still to come
	revives := func() bool {
		at, can := revivalAt(w, a, o)
		if can && at.After(now) {
			revival = at
		}
		return can && !at.After(now)
	}
	switch {
	case o.Held && a.Asleep && o.Settled:
		act.Do, act.Reason = Sleep, "asked to stand down, and it has: closes it, once clean and pushed (R3), and leaves it off until a note or a start wakes it"
	case o.Held && a.Asleep:
		act.Do, act.Reason = Leave, "asked to stand down: waits for it to settle, "+string(o.State)
	case o.Held && a.Stopped != "" && !a.Instance && o.Refusal && o.Settled && !o.StoodDownRefused:
		// A stop asked, found its tree unsaved and ended; the agent saved
		// its work and settled again, and nothing else looks (#139).
		act.Do, act.Reason = Sleep, "its stop was refused over unsaved work, and it has settled since: closes it, once clean and pushed (R3), and leaves it off"
	case o.Held:
		act.Do, act.Reason = Leave, "running, "+string(o.State)
		if o.State == "" || o.State == statecontract.Unknown {
			act.Reason = "held by the launcher; its state is unknown: " + o.Why
		}
		if n := statecontract.Outside(o.Holding, o.OwnPID); n != "" {
			act.Reason += "; " + n
		}
		act = relink(w, a, o, withAccountNote(idleStandDown(act, a, o, now), a, o), now)
	case o.Launching:
		act.Do, act.Reason = Leave, LaunchInFlight
	case !o.Dead && o.State.Running():
		// Claude's own list has its session up, and no launcher of
		// skein's holds it: started by hand, in Superset or with --bg. A
		// start beside it would run a second claude in the same worktree,
		// so it is left to whoever started it, as an adopted
		// session is, until it ends.
		act.Do, act.Reason = Leave, "runs outside skein's launcher, "+string(o.State)+": left to whoever started it until it ends"
		if o.Adopted {
			// Its reports start under it: the plan reads it at its prompt
			// from Claude's own list, as it reads a held one.
			act.Reason = "runs outside skein's launcher, " + string(o.State) + ": " + GuardsOff + "; " + GuardsOn
		}
	case !o.Dead && o.Several:
		// R5: any of them may be this agent, and a start beside them would
		// run another claude in its worktree.
		act.Do, act.Reason = Leave, "its state is unknown: "+o.Why+"; starts nothing beside a session that may be it"
	case !o.Dead && o.BoundRuns:
		// A resume beside it would run its conversation twice.
		act.Do, act.Reason = Leave, "its state is unknown: "+o.Why+"; starts nothing beside the process it is bound to"
	case a.Stopped != "" && !a.Releases && !a.Instance:
		act.Do, act.Reason = Leave, a.Stopped
	case a.Instance && a.Run:
		act.Do, act.Reason = Start, "run: "+a.Why
	case a.Instance:
		return act, false, revival // an instance not running is done; run starts one
	case a.Relinking && o.Dead:
		act.Do = Restart
		act.Then, act.Reason = restart(w, a, o)
	case a.Relinking:
		act.Do, act.Reason = comes(w, a, o, "paused to be linked to Remote Control under its full name")
	case o.Dead && a.OnDemand && a.Held > 0:
		// A note held wakes it as it would one with no pane (#90's way):
		// the pane goes first.
		act.Do = Restart
		act.Then, act.Reason = woken(w, a, o)
		act.Dispatch = true
		act.Reason = "its process exited, and " + o.keptBy() + "; " + act.Reason
	case o.Dead && a.OnDemand && !a.Asleep && !a.Parked && crashed(w, o):
		// The host took it down: not an exit and not a kill, so the
		// rule that keeps an on-demand agent down does not apply.
		act.Do = Restart
		act.Then, act.Reason = restart(w, a, o)
		act.Reason = fmt.Sprintf("the host rebooted at %s after its last start at %s, with no end recorded: a crash, not an exit; %s",
			w.Boot.UTC().Format("15:04Z"), o.RanAt.UTC().Format("15:04Z"), act.Reason)
	case o.Dead && !o.Closed && a.OnDemand && revives():
		act.Do = Restart
		act.Then, act.Reason = restart(w, a, o)
		act.Reason = "on-demand, down with live work (" + o.Live + "): [sweep] restart; " + act.Reason
	case o.Dead && o.Closed && (a.Asleep || a.OnDemand):
		// Closed once, and the launcher still lists it: a second close
		// ends nothing and writes a line every round (#417).
		act.Do, act.Reason = Leave, "its process exited and its pane was closed: left off until skein agent start"
	case o.Dead && a.Asleep:
		// It stood down and its process ended: the pane goes, and it sleeps.
		act.Do, act.Reason = Sleep, "off, and "+LeavesDown
	case o.Dead && a.OnDemand:
		// Only skein start starts it, so a round never does, however it
		// ended: /exit or a kill.
		act.Do, act.Reason = Sleep, "on-demand, and "+LeavesDown+"; skein agent start starts it"
		if w.BootUnread != "" {
			act.Reason += "; boot time unread, so a crash is not told from an exit: " + w.BootUnread
		}
		act.Reason += o.liveUnread()
	case o.Dead:
		act.Do = Restart
		act.Then, act.Reason = restart(w, a, o)
	case a.Adopted:
		act.Do, act.Reason = Leave, AdoptedDown
	case o.AdoptedDown:
		act.Do, act.Reason = comes(w, a, o, "imported, not running")
	case a.OnDemand && a.Held > 0:
		act.Do, act.Reason = woken(w, a, o)
		act.Dispatch = true
	case a.OnDemand && revives():
		act.Do, act.Reason = comes(w, a, o, "on-demand, down with live work ("+o.Live+"): [sweep] restart")
	case a.OnDemand && a.HeldUnread != "":
		act.Do, act.Reason = Leave, "on-demand; its inbox is unread, so nothing wakes it: "+a.HeldUnread
	case a.OnDemand && a.Asleep:
		act.Do, act.Reason = Leave, AsleepNote
	case a.OnDemand && a.Parked:
		act.Do, act.Reason = Leave, ParkedNote
	case a.OnDemand:
		act.Do, act.Reason = Leave, onDemandNote+o.liveUnread()
	case a.Parked:
		// Its conversation and its worktree were both kept for this: the
		// rule resumes it unless a fresh reason holds.
		act.Do, act.Reason = comes(w, a, o, "paused")
	case o.State == statecontract.StoppedUnexpectedly:
		act.Do, act.Reason = comes(w, a, o, "stopped unexpectedly")
	default:
		act.Do, act.Reason = comes(w, a, o, "declared, not running")
	}
	if a.Stopped != "" && a.Releases && !a.Instance && act.Do != Leave {
		act.Reason += "; " + a.Stopped
	}
	return act, true, revival
}

// A Sweep is the roster's [sweep] restart, as the plan reads it: Max,
// Window and Gap are its restart bound (formation.RestartBound).
type Sweep struct {
	Restart bool
	After   time.Duration
	Max     int
	Window  time.Duration
	Gap     time.Duration
}

// Told is whether a's lead is told of it once, by the Engine's rounds: a start refused over
// a process skein did not start, or one the restart bound holds.
func (a Action) Told() bool { return a.Do == Queued && a.Guard == spec.GuardHolder || a.Bounded }

// RestartHeld begins the reason of an agent held by the restart bound, and
// RestartWaits of one whose restart waits out its gap.
const (
	RestartHeld  = "not started again: it went down by itself after each of its last"
	RestartWaits = "its restart waits"
)

// bound holds back act, a start of an agent that went down by itself:
// started Max times in Window, it is held until skein start, and its lead
// is told once (Bounded); else its next start waits Gap, doubled for each
// other start in the window, from its last. An agent skein ended last, one
// skein start names (a person or a lead is the go), or a bound unset passes
// as it was. gapEnds is when a start its gap holds back goes ahead, zero
// where none waits on it.
func (w World) bound(act Action, a Agent, o Observed, now time.Time) (bounded Action, gapEnds time.Time) {
	if !act.Starts() || a.Named || len(o.Unended) == 0 || w.Sweep.Max <= 0 {
		return act, time.Time{}
	}
	last := o.Unended[len(o.Unended)-1]
	n := 0
	for _, at := range o.Unended {
		if last.Sub(at) < w.Sweep.Window {
			n++
		}
	}
	if n >= w.Sweep.Max {
		act.Do, act.Then, act.Bounded, act.Since = Leave, "", true, &last
		act.Reason = fmt.Sprintf("%s %d starts in %s, the last at %s; skein agent start starts it", RestartHeld, n, w.Sweep.Window, last.UTC().Format("15:04Z"))
		return act, time.Time{}
	}
	if n < 2 {
		return act, time.Time{} // one start that went down restarts at once, as before the bound
	}
	gap := w.Sweep.Gap << min(n-2, 20)
	if until := last.Add(gap); now.Before(until) {
		act.Do, act.Then = Leave, ""
		act.Reason = fmt.Sprintf("%s until %s: %d of its starts in %s went down by themselves, so it waits %s after the last", RestartWaits, until.UTC().Format("15:04Z"), n, w.Sweep.Window, gap)
		return act, until
	}
	return act, time.Time{}
}

// revivalAt is when a down on-demand agent starts again for the work it
// still holds, and whether it does: it went down by a crash or an exit of
// its own, not by a stop, a park or a stand-down a person or a lead asked
// since its last start, and not so soon after that start that it would
// start every round, so restart_after past its last start (any time for
// one with none).
func revivalAt(w World, a Agent, o Observed) (time.Time, bool) {
	if !w.Sweep.Restart || o.Live == "" || a.Instance || a.Adopted || a.Asleep || a.Parked || a.Stopped != "" {
		return time.Time{}, false
	}
	if o.Ended == EndedAsked {
		return time.Time{}, false
	}
	if o.RanAt.IsZero() {
		return time.Time{}, true
	}
	return o.RanAt.Add(w.Sweep.After), true
}

// The words of a start held back by the tree, around its parent's name.
const (
	behindParent = "waits for its parent "
	atItsPrompt  = " to be at its prompt"
)

// Behind is the parent a waiting start is held back by, "" where it is held by
// anything else.
func (a Action) Behind() string {
	name, ok := strings.CutPrefix(a.Reason, behindParent)
	if a.Do != Wait || !ok {
		return ""
	}
	return strings.TrimSuffix(name, atItsPrompt)
}

// onDemandNote is what the plan says of an agent on demand and down.
const onDemandNote = "on-demand: skein agent start starts it, or a note sent to it"

// folderUnread begins what the plan adds of a down agent whose folder was not
// read, before why.
const folderUnread = "; its folder is unread, so work it may hold starts nothing: "

// liveUnread is what the plan adds of o's folder where it was not read, else "".
func (o Observed) liveUnread() string {
	if o.LiveUnread == "" {
		return ""
	}
	return folderUnread + o.LiveUnread
}

// OnANote is whether the plan leaves the agent down until a note, or a start of
// its own, wakes it.
func (a Action) OnANote() bool {
	return a.Do == Leave && (a.Reason == onDemandNote || strings.HasPrefix(a.Reason, onDemandNote+folderUnread) || a.Reason == AsleepNote || a.Reason == ParkedNote)
}

// AsleepNote is what plan and status say of an agent asleep and down.
const AsleepNote = statecontract.AsleepNote

// ParkedNote is what plan and status say of an agent parked and down.
const ParkedNote = statecontract.ParkedNote

// sleepy is why a held agent is stood down for being idle: idle at
// least its idle_timeout, as Claude's own record dates it, and not asked
// since a stand-down of it was refused. Never one at the account's limit
// (Limited), which could not take the turn a stand-down asks for, never one
// with idle_timeout never or unset, never one adopted (it is its person's), never one a start names (a
// person asking for it is not stood down idle in the same breath, and its
// config, which the start records, keeps its idle_timeout), and never one
// whose idle start could not be read (R5).
func sleepy(a Agent, o Observed, now time.Time) (string, bool) {
	if at, ok := sleepAt(a, o); !ok || now.Before(at) {
		return "", false
	}
	return fmt.Sprintf("idle %s, past its idle_timeout of %s: asks it to stand down, and leaves it off until a note or a start wakes it",
		now.Sub(o.idleFrom()).Round(time.Minute), a.Effective.IdleTimeout), true
}

// order sorts the starts into the queue's order. An agent that was
// running a moment ago, its pane dead or its session gone unexpectedly,
// goes ahead of every start that waits: the seat it held is the one its
// crash freed. Ordered with the rest, it came behind the agents queued
// before it, and in the live trial a builder killed mid-night lost its seat
// to e2e and waited behind two more. Then priority, then who
// queued first, then the roster's order.
func order(cands []Action, byName map[string]Agent, since func(string) time.Time) {
	running := func(a Action) int {
		// A woken agent's resume is no crash: it queues as a start does.
		if a.Do == Restart || a.Do == Resume && (!byName[a.Agent].OnDemand || byName[a.Agent].Relinking) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(cands, func(x, y Action) int {
		ax, ay := byName[x.Agent], byName[y.Agent]
		if c := cmp.Compare(running(x), running(y)); c != 0 {
			return c
		}
		if c := cmp.Compare(ay.Effective.Priority, ax.Effective.Priority); c != 0 {
			return c
		}
		if c := since(x.Agent).Compare(since(y.Agent)); c != 0 {
			return c
		}
		return cmp.Compare(ax.Index, ay.Index)
	})
}

// comes is a start's action and its reason: how the agent came to be down,
// then the rule's answer for how it comes up.
func comes(w World, a Agent, o Observed, situation string) (string, string) {
	do, why := how(w, a, o)
	return do, situation + "; " + why
}

// restart is what follows closing a dead pane, and why. A process that
// ended is a crash unless it ended 0 with no stand-down asked, which is the
// agent finished (Ended is the rule's).
// crashed is a dead process the host took with it: skein's last line for it
// is a start before the machine booted, and the runtime saw no end since. A
// boot time not read, or an end not read, is no crash (R5, R9).
func crashed(w World, o Observed) bool {
	return !w.Boot.IsZero() && !o.RanAt.IsZero() && o.RanAt.Before(w.Boot) && o.EndSeen == spec.No
}

func restart(w World, a Agent, o Observed) (string, string) {
	exited := "its process exited"
	if o.Exit != nil {
		exited = fmt.Sprintf("its process exited %d", *o.Exit)
	}
	return comes(w, a, o, exited+", and "+o.keptBy())
}

// keptBy is who kept a dead session and what of it, in the launcher's own
// words, and the close that comes first: "<launcher> kept its pane: closes
// the pane". It said pane whatever launcher held it.
func (o Observed) keptBy() string {
	who := cmp.Or(o.Handle.Launcher, "the launcher")
	what := spec.LauncherCaps{Kept: o.Kept}.KeptWord()
	return who + " kept its " + what + ": closes the " + what
}

// woken is what a note held for an on-demand agent does: starts it, or
// resumes its conversation where the rule says, with the notes.
func woken(w World, a Agent, o Observed) (string, string) {
	woken, them := "woken: a note is held in its inbox", "it"
	if a.Held > 1 {
		woken, them = fmt.Sprintf("woken: %d notes are held in its inbox", a.Held), "them"
	}
	do, why := comes(w, a, o, woken)
	return do, why + ", with " + them
}

func cloneFleet(f contract.Fleet) contract.Fleet {
	c := f
	c.ByTeam, c.ByKind, c.MachineBy = map[string]int{}, map[string]int{}, map[string]int{}
	for k, v := range f.ByTeam {
		c.ByTeam[k] = v
	}
	for k, v := range f.ByKind {
		c.ByKind[k] = v
	}
	for k, v := range f.MachineBy {
		c.MachineBy[k] = v
	}
	return c
}

// holdersOf is, for a start that resumes, the session o would resume, the live processes holding it
// that are not the agent's own, and why they could not be read (#315).
func holdersOf(o Observed, resume bool) (string, []contract.Held, string) {
	if !resume {
		return "", nil, ""
	}
	var held []contract.Held
	for _, h := range statecontract.Others(o.Holding, o.OwnPID, !o.Held || o.Dead) {
		held = append(held, contract.Held{PID: h.PID, Started: h.Started})
	}
	return o.Session, held, o.HoldersUnread
}

// idleStandDown is act with the idle_timeout stand-down applied, unless the
// operator has focused on a: then it stays as it is, with why
// it waits.
func idleStandDown(act Action, a Agent, o Observed, now time.Time) Action {
	why, ok := sleepy(a, o, now)
	switch {
	case ok && a.WithYou != "":
		act.Reason += "; " + a.WithYou + ": its idle stand-down waits (" + why + ")"
	case ok:
		act.Do, act.Reason = Sleep, why
	}
	return act
}

// withAccountNote adds accountNote to a leave's reason.
func withAccountNote(act Action, a Agent, o Observed) Action {
	if act.Do == Leave {
		act.Reason += accountNote(a, o)
	}
	return act
}

// accountNote is what a leave of a running agent adds when a command has a
// say in its account: it is never moved while it runs.
func accountNote(a Agent, o Observed) string {
	runs := o.Home
	switch {
	case a.AccountAsked:
		if runs == "" {
			runs = "a home that is unread"
		}
		if runs == a.Account {
			return ""
		}
		return "; runs on " + runs + "; pause it, then start with --account to move it"
	case a.AccountBound:
		roster := a.Effective.Account
		if roster == "" {
			roster = "auto"
		}
		if roster == a.Account {
			return ""
		}
		return fmt.Sprintf("; runs on %s (from the command); the roster says %s from its next start after a stop", a.Account, roster)
	}
	return ""
}
