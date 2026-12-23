// Package statusread is the status report's reading of a project's agents:
// each declared one matched to its session record, its state and its notes,
// and the sessions no agent matched. It only reads. It is the Host's: it
// takes the roster, the plan's words and the machine's readers as values.
package statusread

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Reader reads one project's agents under Dirs.
type Reader struct {
	Dirs    paths.Dirs
	Project string
	// Alive is the process table's word on a record's pid, and Holder its
	// word on the processes that hold a session.
	Alive, Holder spec.Liveness
	Now           func() time.Time
}

// A Member is one declared agent, as the roster has it.
type Member struct{ Name, Role, Team, ReportsTo, Worktree string }

// Words are the plan's notes the report says of an adopted agent.
type Words struct {
	AdoptedDown, GuardsOff, GuardsOn string
	// Link is what is said of an agent's Remote Control link after a switch
	// of account (plan.LinkNote), "" for nothing; nil says nothing.
	Link func(agent string, runs ledger.Runs, version, link string) string
}

// Input is what a Report is read from.
type Input struct {
	// Ledger, when not nil, is the fleet's ledger as the round read it,
	// which Report reads in place of asking the ledger again; nil, Report
	// takes it through the process's index (ledger.TakeNow).
	Ledger *ledger.Taken

	Members []Member
	Reads   []spec.SessionRead
	// Candidates are the members as records are matched to them, and
	// Unbound why a member's binding could not be read.
	Candidates []contract.Candidate
	Unbound    map[string]string
	// Folders are where the project's sessions work.
	Folders []string
	// Held are the agents a person's stop holds down, and Limits each
	// agent's context limit, with the share it is warned at and the window
	// its context's rise is read over, and its model and effort, as its
	// start passes them.
	Held   map[string]bool
	Limits map[string]ContextLimit
	// Hooks is the hook events' last word on the matched sessions, or why
	// they could not be read.
	Hooks func(d paths.Dirs, project string, found map[string][]spec.SessionRead) (map[string]*contract.HookReading, error)
	// Untrusted is the root of dir's repository where the runtime does not
	// trust it, "" otherwise.
	Untrusted func(dir string) string
	Words     Words
	Drift     observed.Drift
}

// A ContextLimit is an agent's context limit in tokens, the share of it in
// percent its warning is at, how far back its context's rise is read, and
// the model and effort its start passes the runtime.
type ContextLimit struct {
	Tokens, WarnShare int
	Window            time.Duration
	Model, Effort     string
}

// An Agent is the reading of one declared agent.
type Agent struct {
	Member
	State, Why, Note, Source, Home, ID, Session string
	// Model and Effort are the roster's, with every level applied.
	Model, Effort     string
	PID, ContextLimit int
	Adopted           bool
	// Several, BoundRuns and AdoptedDown are observed.Answer's, for the plan.
	Several, BoundRuns, AdoptedDown bool
	// Busy is a record of a session of it that says busy, for the plan.
	Busy bool
	// NoSession is that no session record matched it and every record read:
	// it runs nothing the runtime knows of, whatever else is unread.
	NoSession bool
	// LedgerDown is that its binding was read and the ledger was not, for
	// the Engine being down alone: a state left unknown is unknown for that.
	LedgerDown bool
	// IdleSince is when an idle session went idle, zero when it is not idle
	// or the record does not say: the hook events' word where they said
	// idle, the record's otherwise.
	IdleSince time.Time
	// Started is the ledger's last start of an agent read with no session
	// record, and zero otherwise.
	Started time.Time
	// Resumed is the note naming a session resumed outside skein.
	Resumed string
	// Says is the state with no hook event in it (runtimeSays), Unknown while
	// one of its events has no row yet.
	Says contract.State
	// Link is what Note says of its Remote Control link, "" for nothing.
	Link string
}

// An Other is a session record no declared agent matched.
type Other struct {
	PID                   int
	Cwd, Name, State, Why string
}

// A Report is what was read of the agents, and of the sessions beside them.
type Report struct {
	Agents []Agent
	Others []Other
	// Elsewhere is how many sessions run outside the project's folders.
	Elsewhere int
	// HooksUnread says the hook events were not read, why, and what the
	// states are read from instead, "" when they were read (R5).
	HooksUnread string
}

// Report matches each record to its agent in this order, strongest first: the session id
// skein minted, the agent's binding, then its folder with links followed,
// the folder only for an agent nothing stronger matched.
// Never the folder's name, which two clones can share. A record no agent matches is listed under
// others and left alone (R2).
func (r Reader) Report(ctx context.Context, in Input) Report {
	var out Report
	var f facts
	in.Ledger = in.taken(r)
	f.lines, _, f.ledgerErr = in.Ledger.Read()
	f.project = observe.Match(in.Reads, in.Candidates).Living(func(rd spec.SessionRead) spec.Tri { return observe.Alive(rd, r.Alive) })
	hooks, err := in.Hooks(r.Dirs, r.Project, f.project.Found)
	if err != nil {
		out.HooksUnread = err.Error() + "; the hook events are unread, so states are read from the runtime's session list and records"
	}
	f.hooks = hooks
	f.pending, f.pendingErr = unsent.Agents(r.Dirs.State, r.Project, r.Now())
	for _, m := range in.Members {
		out.Agents = append(out.Agents, r.agent(ctx, in, f, m))
	}
	out.Others, out.Elsewhere = r.others(in.Folders, f.project.Unmatched)
	return out
}

// facts are what a Report reads once for every agent.
type facts struct {
	lines     []ledger.Line
	ledgerErr error
	project   observed.Project
	hooks     map[string]*contract.HookReading
	// pending are the agents with an event that has no row yet, and
	// pendingErr why they could not be read.
	pending    map[string]time.Time
	pendingErr error
}

// observed is what f holds of the declared agent named name, as the state
// is derived from it.
func (r Reader) observed(in Input, f facts, name string) observed.Agent {
	mine, dir := f.project.Found[name], dirOf(in.Candidates, name)
	a := observed.Agent{Binding: boundTo(in.Candidates, name), Records: mine, Held: in.Held[name], LedgerRead: f.ledgerErr == nil, Hook: observe.HookOf(f.hooks, mine),
		Untrusted: func() string { return in.Untrusted(dir) }}
	if u := in.Unbound[name]; u != "" {
		a.BindingErr = errors.New(u)
	}
	if a.LedgerRead {
		a.Ran, a.Clean = in.ended(f.lines, name)
	}
	if len(mine) == 1 {
		a.Alive = observe.Alive(mine[0], r.Alive)
	}
	return a
}

// agent is the reading of m, one declared agent.
func (r Reader) agent(ctx context.Context, in Input, f facts, m Member) Agent {
	l := in.Limits[m.Name]
	s := Agent{Member: m, ContextLimit: l.Tokens, Model: l.Model, Effort: l.Effort}
	a := r.observed(in, f, m.Name)
	ans := observe.Derive(a, f.project, r.Alive, in.Drift)
	d := ans.Derived
	s.BoundRuns, s.Several, s.AdoptedDown = ans.BoundRuns, ans.Several, ans.AdoptedDown
	s.NoSession = len(a.Records) == 0 && f.project.Unreadable == 0
	s.LedgerDown = ledgerDown(a, f.ledgerErr)
	if ans.Unended {
		s.Started = in.lastStart(f.lines, m.Name)
	}
	if ans.AdoptedDown {
		d.Note = in.Words.AdoptedDown
	}
	s.Busy = r.saysBusy(a.Records)
	link := ""
	if len(a.Records) == 1 {
		rd := a.Records[0]
		s.PID, s.Session, s.Home, s.ID = rd.Record.PID, rd.Record.SessionID, rd.Home, rd.Record.ShortID
		s.IdleSince = idleSince(d, rd, a.Hook)
		s.Adopted = adoptedOutside(in.Candidates, m.Name, rd, d)
		if a.LedgerRead && d.State.Running() {
			link = in.linkNote(f.lines, m.Name, rd.Record)
		}
	}
	s.State, s.Why, s.Note, s.Source = string(d.State), d.Why, d.Note, d.Source
	s.Says = runtimeSays(a, d.State)
	if _, waits := f.pending[m.Name]; waits || f.pendingErr != nil || s.Adopted {
		s.Says = contract.Unknown // an event of it is on its way, or it has none of skein's hooks
	}
	if d.Asks != "" {
		s.Note += "; it asks for " + d.Asks // what a lead can send it another route around
	}
	s.Note = withRefused(s.Note, a.Hook, d.State)
	s.Link = link
	if link != "" {
		s.Note = strings.TrimPrefix(s.Note+"; "+link, "; ")
	}
	s.markResumed(r.resumedNote(ctx, in.Reads, m.Name, dirOf(in.Candidates, m.Name)))
	s.Note = r.withHolders(s.Note, in.Reads, s.Session, a.Binding, s.PID)
	s.Note = lifecycle.WithHeld(lifecycle.WithRunningHeld(r.Dirs, r.withOutside(s.Note, m.Name, in.Reads, s.Session, a.Binding), r.Project, m.Name, d.State.Running(), r.Now()), lifecycle.HeldFor(r.Dirs, r.Project, m.Name, r.Now()))
	s.Note = lifecycle.WithWaiting(s.Note, r.Dirs, r.Project, m.Name)
	s.markAdopted(in.Words)
	return s
}

// saysBusy is whether a record of records, its process not known to have
// ended, says busy.
func (r Reader) saysBusy(records []spec.SessionRead) bool {
	return slices.ContainsFunc(records, func(rd spec.SessionRead) bool {
		return rd.Err == nil && rd.Record.Status == spec.StatusBusy && observe.Alive(rd, r.Alive) != spec.No
	})
}

// ledgerDown is whether a's binding was read and its ledger was not, for the
// Engine being down alone.
func ledgerDown(a observed.Agent, ledgerErr error) bool {
	return a.BindingErr == nil && errors.Is(ledgerErr, spec.ErrEngineDown)
}

// runtimeSays is a's state from the runtime's list or its records alone,
// which an audit of the hook events is held to: derived, what a session says
// is the events' word first. Unknown is no evidence: a list the runtime did
// not give, more than one session, or a turn that ended on background tasks,
// whose session the runtime lists as busy while they run.
func runtimeSays(a observed.Agent, derived contract.State) contract.State {
	if a.Alive != spec.Yes {
		if len(a.Records) > 1 || derived.Running() {
			return contract.Unknown
		}
		return derived
	}
	rd, h := a.Records[0], a.Hook
	if rd.Err != nil || h != nil && h.Turn == contract.HookTurnEnd && h.Background > 0 {
		return contract.Unknown
	}
	switch rd.Record.Status {
	case spec.StatusBusy:
		return contract.Working
	case spec.StatusIdle:
		return contract.Idle
	case spec.StatusWaiting:
		return contract.WaitingOnYou
	}
	return contract.Unknown
}

// idleSince is when the session rd, derived d, went idle, zero when it is
// not idle or its record was not read: the hook events' word where they
// said idle, since the record's status time can stand still through turns
// it never saw, and the record's otherwise.
func idleSince(d contract.Derived, rd spec.SessionRead, hook *contract.HookReading) time.Time {
	switch {
	case d.State != contract.Idle || rd.Err != nil:
		return time.Time{}
	case d.Source == contract.SourceHook && hook != nil:
		return hook.Prompted()
	}
	return rd.Record.Since()
}

// others are the running sessions no agent matched in folders, in pid
// order, and how many run elsewhere on the machine.
func (r Reader) others(folders []string, unmatched []spec.SessionRead) ([]Other, int) {
	out, elsewhere := []Other{}, 0
	for _, rd := range unmatched {
		o := Other{PID: rd.PID(), Cwd: rd.Record.Cwd, Name: rd.Record.Name}
		alive := observe.Alive(rd, r.Alive)
		if alive == spec.No || (rd.Err == nil && rd.Record.PID <= 0 && rd.Record.BgState != "") {
			continue // a record its process outlived, or a finished background session: nothing runs
		}
		if rd.Err == nil && rd.Record.Cwd != "" && !slices.ContainsFunc(folders, func(dir string) bool { return state.Within(rd.Record.Cwd, dir, spec.WiredSameFolder()) }) {
			elsewhere++ // another project's, or nobody's: not here
			continue
		}
		d := observe.Session(rd, alive)
		o.State, o.Why = string(d.State), d.Why
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b Other) int { return cmp.Compare(a.PID, b.PID) })
	return out, elsewhere
}

// dirOf is agent's folder among cands, "" when it has none.
func dirOf(cands []contract.Candidate, agent string) string {
	for _, c := range cands {
		if c.Agent == agent {
			return c.Dir
		}
	}
	return ""
}

// boundTo is agent's binding among cands, nil for none.
func boundTo(cands []contract.Candidate, agent string) *state.Binding {
	for _, c := range cands {
		if c.Agent == agent {
			return c.Binding
		}
	}
	return nil
}

// adoptedOutside is whether one of cands, agent's, has a binding that is
// adopt's and names the session rd, which runs: a session skein starts has
// its binding rewritten by its SessionStart hook, so one still bound by
// adopt has not started through skein since.
func adoptedOutside(cands []contract.Candidate, agent string, rd spec.SessionRead, d contract.Derived) bool {
	for _, c := range cands {
		if b := c.Binding; c.Agent == agent && b != nil && b.Source == state.SourceAdopt && b.SessionID != "" && b.SessionID == rd.Record.SessionID && d.State.Running() {
			return true
		}
	}
	return false
}

// LastStart is when the ledger last started, resumed or adopted agent.
func LastStart(lines []ledger.Line, agent string) time.Time {
	var at time.Time
	for _, l := range lines {
		if l.Agent == agent && (l.Action == ledger.Started || l.Action == ledger.Resumed || l.Action == ledger.Adopted) {
			at = l.At
		}
	}
	return at
}

// StatusDrift is status's side of each question it and the view decide
// apart today (observed.Drift): each is a ticket.
func StatusDrift() observed.Drift {
	return observed.Drift{BoundRuns: true, AdoptedDown: true, DeadUnlogged: true,
		Count: func(n int) string { return english.Plural(n, "session record", "session records") }}
}

// folds is the fleet's index where in carries the round's ledger and the
// index answers for it.
func (in Input) folds() (*ledger.Index, bool) {
	if in.Ledger == nil {
		return nil, false
	}
	return in.Ledger.Folds()
}

// ended is what the ledger says of agent's last session: from the
// fleet's index where it answers, else from lines.
func (in Input) ended(lines []ledger.Line, agent string) (ran, clean spec.Tri) {
	if x, ok := in.folds(); ok {
		return x.Ended(agent)
	}
	return ledger.Ended(lines, agent)
}

// lastStart is LastStart, from the fleet's index where it answers.
func (in Input) lastStart(lines []ledger.Line, agent string) time.Time {
	if x, ok := in.folds(); ok {
		return x.LastStart(agent)
	}
	return LastStart(lines, agent)
}

// linkNote is what Words.Link says of agent's Remote Control link, its
// session's record rec beside what the ledger holds of its run.
func (in Input) linkNote(lines []ledger.Line, agent string, rec spec.Session) string {
	if in.Words.Link == nil {
		return ""
	}
	var runs ledger.Runs
	if x, ok := in.folds(); ok {
		runs = x.RunsOf(agent)
	} else {
		runs = ledger.RunsOf(lines, agent)
	}
	return in.Words.Link(agent, runs, rec.Version, rec.RemoteLink)
}

// taken is the round's ledger where in carries one, else the ledger taken
// now through this process's index of it (ledger.TakeNow), which asks only
// for the lines past its last read: a command the worker serves reads the
// history its rounds have not, never all of it again.
func (in Input) taken(r Reader) *ledger.Taken {
	if in.Ledger != nil {
		return in.Ledger
	}
	t := ledger.TakeNow(r.Dirs, r.Project)
	return &t
}

// withRefused is note with what h says of a refused last call, for a session
// that still runs.
func withRefused(note string, h *contract.HookReading, st contract.State) string {
	n := h.RefusedNote()
	if n == "" || !st.Running() {
		return note
	}
	return strings.TrimPrefix(note+"; "+n, "; ")
}
