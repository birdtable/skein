package cmd

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/standdowns"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

func (r reading) Bound(agent string) (loop.Bound, error) {
	b, err := r.at.Bindings.Read(rootCtx(), agent)
	out := loop.Bound{Session: b.SessionID, Transcript: b.Transcript, Home: b.Home, Account: b.Account, PID: b.PID, PIDStart: b.PIDStart,
		Adopted: b.Source == SourceAdopt, Closed: b.Source == bound.SourceAdoptClosed}
	if b.AccountBy == bound.AccountByCommand {
		out.CommandHome, out.By = b.Home, b.AccountBy
	}
	return out, err
}

func (r reading) Instance(name string) (plan.Agent, bool) {
	m := instanceName.FindStringSubmatch(name)
	if m == nil || !slices.Contains(r.fl.Tree.Kinds(), m[1]) {
		return plan.Agent{}, false
	}
	project := r.fl.Roster.Project
	in := r.at.Instance(context.Background(), name) //nolint:forbidigo // Instance is handed no context; the call is bounded by launchWait
	return plan.Agent{Name: name, Kind: m[1], Team: in.Team, Parent: in.Parent, Instance: true,
		Effective: roster.Effective{Project: project, Agent: name, Kind: m[1]}}, true
}

// Listing is the status report's reading, kept on the fleet for what asks
// it after the read.
func (r reading) Listing(ctx context.Context, observed map[string]plan.Observed, listErr error) loop.Listing {
	ctx = r.at.Within(ctx)
	l := sessions(ctx, r.fl.Homes)
	rep := statusRead{dirs: r.fl.Dirs, ledger: r.fl.taken(), of: r.of}.report(ctx, r.fl.Roster, l.Reads)
	if len(r.fl.Homes) == 0 || (len(l.Reads) == 0 && allUnread(l.Unread, r.fl.Homes)) {
		for i := range rep.Agents {
			rep.Agents[i].State, rep.Agents[i].Why, rep.Agents[i].gone = string(contract.Unknown), "no config home could be read: "+strings.Join(l.Unread, "; "), false
		}
	}
	for i := range rep.Agents {
		// an old "held" must not outlive a session that ran since
		rep.Agents[i].pane = &spec.ShownPane{Why: "its state was read without its pane"}
	}
	for _, a := range panesToRead(&rep) {
		hold, err := loop.PaneOf(observed[a.Name], listErr)
		a.pane = observe.ShownPane(hold, err, a.started)
		markPane(a, hold, err)
	}
	blind(&rep, l.NoList)
	named := rep.Agents
	if len(r.of) > 0 {
		rep = r.merged(rep)
		readContexts(ctx, r.fl.Roster, &rep, r.fl.Homes, fleetNow(), contextLimits(r.fl.Dirs, r.fl.Roster))
	} else {
		readFleetUse(ctx, r.fl, &rep)
	}
	r.fl.report = rep
	out := loop.Listing{Reads: l.Reads, NoList: l.NoList, Partial: loop.PartOf(rep.hooksUnread, besideContexts(rep.Unread))}
	job, jobEnded := r.jobsOf()
	for _, a := range named {
		out.Agents = append(out.Agents, loop.Seen{Job: job(a.Name), JobEnded: jobEnded(a.Name), Name: a.Name, Session: a.Session, State: a.State, Why: a.Why, Note: a.Note, Adopted: a.Adopted,
			Several: a.several, BoundRuns: a.boundRuns, AdoptedDown: a.adoptedDown, Gone: a.gone, IdleSince: a.idleSince, Busy: a.busy})
	}
	return out
}

// jobsOf is, by agent, why a skein job keeps it from being idle ("" for none), and when
// its last one let its slot go. Where a job's slots could not be read, an agent not seen
// in another may hold one (R5).
func (r reading) jobsOf() (job func(agent string) string, ended func(agent string) time.Time) {
	job, ended = func(string) string { return "" }, func(string) time.Time { return time.Time{} }
	slots := machineOf(r.fl.Tree.Machine).JobSlots()
	if len(slots) == 0 {
		return job, ended
	}
	held, _, unread := jobs.AgentsHolding(r.fl.Dirs, r.fl.Roster.Project, slots)
	job = func(agent string) string {
		switch {
		case held[agent] > 0:
			return "it holds or waits for a skein job's slot"
		case len(unread) > 0:
			return "whether it holds a skein job's slot was not read"
		}
		return ""
	}
	if x, ok := r.fl.folds(); ok {
		return job, x.JobEnded
	}
	if lines, _, err := r.fl.readLedger(); err == nil {
		ended = func(agent string) time.Time { return ledger.JobEnded(lines, agent) }
	}
	return job, ended
}

// merged is the status before this read with each agent of now, the ones
// read, in place of its own, and what now left unread.
func (r reading) merged(now StatusReport) StatusReport {
	by := make(map[string]AgentStatus, len(now.Agents))
	for _, a := range now.Agents {
		by[a.Name] = a
	}
	out := r.was
	out.Agents = slices.Clone(r.was.Agents)
	for i, a := range out.Agents {
		if n, ok := by[a.Name]; ok {
			out.Agents[i] = n
		}
	}
	out.of = r.fl.of
	out.hooksUnread, out.cands, out.NoList, out.Unread = now.hooksUnread, now.cands, now.NoList, now.Unread
	return out
}

func (r reading) Launched(agent string) (string, error) {
	return readLaunched(r.fl.Dirs, r.fl.Roster.Project, agent)
}

func (r reading) Size(home, session string) func() int64 { return r.fl.sizeIn(home, session) }

func (r reading) Holders(o *plan.Observed, reads []spec.SessionRead) {
	var unread []string
	o.Holding, unread = state.HoldersRead(reads, o.Session, proc.Alive)
	o.HoldersUnread = strings.Join(unread, "; ")
}

// StandDown is what is on record of agent's stand-down request.
func (r reading) StandDown(agent string) (loop.StandDown, error) {
	d, project := r.fl.Dirs, r.fl.Roster.Project
	req, err := standdowns.Read(d, project, agent)
	if err != nil {
		return loop.StandDown{}, err
	}
	delivered := func() bool { return standdowns.Delivered(d, project, agent, req) }
	return loop.StandDown{Delivered: delivered, RefusedAt: standdowns.RefusedAt(d, project, agent, req)}, nil
}

// Log is the round's ledger as the loop asks it: the fleet's index where
// it answers for the round's ledger, which reads only what is new, else
// the lines walked.
func (r reading) Log() (loop.Log, error) {
	if x, ok := r.fl.folds(); ok {
		return logIndex{x}, nil
	}
	lines, _, err := r.fl.readLedger()
	return logLines{lines, err}, err
}

// logIndex is the round's ledger as the fleet's index keeps it, answering
// what logLines does.
type logIndex struct{ x *ledger.Index }

func (l logIndex) Closed(agent string) bool          { return l.x.ClosedSince(agent) }
func (l logIndex) Fresh(agent string) bool           { return l.x.FreshAsked(agent) }
func (l logIndex) Account(agent string) string       { return l.x.AccountAsked(agent) }
func (l logIndex) QueuedSince() map[string]time.Time { return l.x.QueuedSince() }
func (l logIndex) Ending(agent string) (bool, bool)  { return l.x.Ending(agent) }
func (l logIndex) Runs(agent string) plan.Runs       { return plan.Runs(l.x.RunsOf(agent)) }

// NoRelink is machine.toml's [accounts] relink = false.
func (r reading) NoRelink() bool { return !machineOf(r.fl.Tree.Machine).Accounts.Relinks() }

// MovesApproved is machine.toml's [accounts] approve_moves.
func (r reading) MovesApproved() bool { return r.fl.approvesMoves() }

func (r reading) Pick(pin string) (spec.Account, error) { return r.fl.found.Account(pin) }

// logLines is the ledger as read, as the loop asks of it.
type logLines struct {
	lines []ledger.Line
	err   error
}

func (l logLines) Closed(agent string) bool          { return ledger.ClosedSince(l.lines, agent) }
func (l logLines) Fresh(agent string) bool           { return ledger.FreshAsked(l.lines, agent) }
func (l logLines) Account(agent string) string       { return ledger.AccountAsked(l.lines, agent) }
func (l logLines) QueuedSince() map[string]time.Time { return ledger.QueuedSince(l.lines) }
