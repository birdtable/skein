package cmd

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
)

// read is the loop's Read of this fleet, over this machine; readKept is
// send's and start's, from what the Engine's worker kept while it is young,
// its age said (loop.Crew.ReadKept).
func (fl *crew) read(ctx context.Context) { fl.Read(ctx, fl.reading()) }
func (fl *crew) readKept(ctx context.Context) {
	printEach(con.Note, "", fl.ReadKept(ctx, fl.reading()))
}

// reading is a read's Host, taking nothing of the Engine yet.
func (fl *crew) reading() reading {
	return reading{fl, &taken{bindings: bound.NewCache(fl.Dirs, fl.Roster.Project)}}
}

// reading is the Host's side of a fleet's read. It asks the Engine for the
// fleet's bindings once, and its instances once if a running name the roster
// does not declare asks for one, and answers every agent from what came
// back: a round's calls to the Engine do not grow with the roster.
type reading struct {
	fl *crew
	at *taken
}

// taken is what one read took of the Engine's rows, each on its first use.
type taken struct {
	bindings *bound.Cache

	instances   map[string]spec.Instance
	instancesOK bool
}

func (r reading) Bound(agent string) (loop.Bound, error) {
	b, err := r.at.bindings.Read(rootCtx(), agent)
	out := loop.Bound{Session: b.SessionID, Transcript: b.Transcript, Home: b.Home, Account: b.Account, PID: b.PID,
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
	l := r.at
	if !l.instancesOK {
		got, err := readInstances(context.Background(), r.fl.Dirs, project) //nolint:forbidigo // Instance is handed no context; the call is bounded by launchWait
		if err == nil {
			l.instances = got
		}
		l.instancesOK = true
	}
	in := l.instances[name] // an instance the list did not read is the kind's alone, as a read that failed was
	return plan.Agent{Name: name, Kind: m[1], Team: in.Team, Parent: in.Parent, Instance: true,
		Effective: config.Effective{Project: project, Agent: name, Kind: m[1]}}, true
}

// Listing is the status report's reading, kept on the fleet for what asks
// it after the read.
func (r reading) Listing(ctx context.Context, observed map[string]plan.Observed, listErr error) loop.Listing {
	ctx = bound.WithCache(ctx, r.at.bindings)
	l := sessions(ctx, r.fl.Homes)
	rep := statusRead{dirs: r.fl.Dirs}.report(ctx, r.fl.Roster, l.Reads)
	if len(r.fl.Homes) == 0 || (len(l.Reads) == 0 && allUnread(l.Unread, r.fl.Homes)) {
		for i := range rep.Agents {
			rep.Agents[i].State, rep.Agents[i].Why = string(contract.Unknown), "no config home could be read: "+strings.Join(l.Unread, "; ")
		}
	}
	for _, a := range panesToRead(&rep) {
		hold, err := loop.PaneOf(observed[a.Name], listErr)
		markPane(a, hold, err)
	}
	blind(&rep, l.NoList)
	readFleetUse(ctx, r.fl, &rep)
	r.fl.report = rep
	out := loop.Listing{Reads: l.Reads, NoList: l.NoList, Partial: rep.hooksUnread != "" || len(rep.Unread) > 0}
	for _, a := range rep.Agents {
		out.Agents = append(out.Agents, loop.Seen{Name: a.Name, Session: a.Session, State: a.State, Why: a.Why, Note: a.Note, Adopted: a.Adopted,
			Several: a.several, BoundRuns: a.boundRuns, AdoptedDown: a.adoptedDown, IdleSince: a.idleSince})
	}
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
	req, err := standdown.Read(d, project, agent)
	if err != nil {
		return loop.StandDown{}, err
	}
	delivered := func() bool { return standdown.Delivered(d, project, agent, req) }
	return loop.StandDown{Delivered: delivered, RefusedAt: standdown.RefusedAt(d, project, agent, req)}, nil
}

func (r reading) Log() (loop.Log, error) {
	lines, _, err := ledger.Read(r.fl.Dirs, r.fl.Roster.Project)
	return logLines{lines, err}, err
}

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
func (l logLines) Tickets() loop.Tickets             { return heldTickets(l.lines, l.err) }
