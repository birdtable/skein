package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
)

// read fills fl.agents and fl.world from the roster, the launcher and
// Claude's own list. Nothing it reads changes anything.
func (fl *crew) read(ctx context.Context) {
	f, t := fl.f, fl.tree
	w := plan.World{Project: f.Project, Observed: map[string]plan.Observed{}, Since: map[string]time.Time{},
		Fleet: guard.Fleet{ByTeam: map[string]int{}, ByKind: map[string]int{}, MachineBy: map[string]int{}}}
	fl.agents = nil
	team := map[string]string{}
	for i, a := range f.Agents {
		e, err := t.Resolve(a.Name)
		if err != nil {
			w.Unread = "the config of " + a.Name + ": " + err.Error()
			break
		}
		parent := a.ReportsTo
		if parent == formation.Operator {
			parent = ""
		}
		team[a.Name] = a.Team
		b, err := bound.Read(fl.dirs, f.Project, a.Name)
		adopted := err == nil && b.Source == SourceAdopt
		fl.agents = append(fl.agents, fl.counted(commandBound(plan.Agent{Name: a.Name, Kind: e.Kind, Team: a.Team, Parent: parent, Index: i, Effective: e,
			OnDemand: a.OnDemand(), Adopted: adopted}, b, err)))
	}
	if err := fl.holdStopped(); err != nil {
		w.Unread = "the stops that hold agents down: " + err.Error()
	}
	held, listErr := fl.held(ctx)
	if listErr != nil {
		w.Unread = fmt.Sprintf("the %s launcher could not list what it holds: %v", fl.l.Name(), listErr)
	}
	roster := map[string]bool{}
	for _, a := range fl.agents {
		roster[a.Name] = true
	}
	for i, s := range fl.states(ctx, held) {
		h, hold, err := held[i], s.hold, s.err
		o := plan.Observed{Handle: h}
		switch {
		case err != nil || hold.Is == spec.HoldUnread:
			o.Held, o.State, o.Why = true, contract.Unknown, fmt.Sprintf("the launcher could not say whether it still runs: %v", err)
		case hold.Is == spec.HoldHeld:
			o.Held = true
		default:
			o.Dead, o.Exit, o.Kept = true, hold.Exit, lifecycle.Kept(fl.l, h.Launcher)
		}
		w.Observed[h.Agent] = o
		if o.Dead {
			continue
		}
		w.Fleet.Running++
		kind, tm := h.Agent, team[h.Agent]
		if !roster[h.Agent] {
			if m := instanceName.FindStringSubmatch(h.Agent); m != nil && slices.Contains(t.Kinds(), m[1]) {
				kind = m[1]
				in, _ := readInstance(fl.dirs, f.Project, h.Agent)
				tm = in.Team
				fl.agents = append(fl.agents, plan.Agent{Name: h.Agent, Kind: kind, Team: tm, Parent: in.Parent, Instance: true,
					Effective: config.Effective{Project: f.Project, Agent: h.Agent, Kind: kind}})
			}
		} else {
			for _, a := range fl.agents {
				if a.Name == h.Agent {
					kind = a.Kind
				}
			}
		}
		w.Fleet.ByKind[kind]++
		if tm != "" {
			w.Fleet.ByTeam[tm]++
		}
	}
	fl.countMachine(ctx, &w)
	fl.observeStates(ctx, &w, listErr)
	if lines, _, err := ledger.Read(fl.dirs, f.Project); err == nil {
		w.Since = ledger.QueuedSince(lines)
		markClosed(&w, lines)
		markFresh(fl.agents, lines)
		markQueuedAccount(fl.agents, lines)
	}
	fl.markWithYou()
	fl.markPastLimit()
	fl.markAccount()
	w.Agents = fl.agents
	w.Pick = fl.found.Account
	fl.world = w
	fl.observeEnds(&fl.world)
	fl.observeCrash(&fl.world)
}

// markPastLimit marks each agent with this command's --past-limit.
func (fl *crew) markPastLimit() {
	for i := range fl.agents {
		fl.agents[i].PastLimit = fl.pastLimit
	}
}

// commandBound is ag on the home a command put it on, while its binding b (read
// without err) says so: its restarts stay there until a stop ends it.
func commandBound(ag plan.Agent, b bound.Binding, err error) plan.Agent {
	if err == nil && b.AccountBy == bound.AccountByCommand && b.Home != "" {
		ag.Account, ag.AccountBy, ag.AccountBound = b.Home, bound.AccountByCommand, true
	}
	return ag
}

// markAccount marks each roster agent with this command's --account, which
// replaces whatever the roster, the binding or the queue held.
func (fl *crew) markAccount() {
	if fl.account == "" {
		return
	}
	for i := range fl.agents {
		if !fl.agents[i].Instance {
			fl.agents[i] = fl.agents[i].OnAccount(fl.account)
		}
	}
}

// markQueuedAccount puts each agent whose start was queued with --account on
// it for the start that runs it, as markFresh does --fresh.
func markQueuedAccount(agents []plan.Agent, lines []ledger.Line) {
	for i := range agents {
		if acct := ledger.AccountAsked(lines, agents[i].Name); acct != "" {
			agents[i].Account, agents[i].AccountBy, agents[i].AccountBound = acct, bound.AccountByCommand, false
		}
	}
}

// markFresh marks each agent whose start was queued with --fresh, so it is
// fresh when its room comes.
func markFresh(agents []plan.Agent, lines []ledger.Line) {
	for i := range agents {
		agents[i].Fresh = agents[i].Fresh || ledger.FreshAsked(lines, agents[i].Name)
	}
}

// markClosed marks each exited session whose last line in the log is its
// close, so the plan does not close it again.
func markClosed(w *plan.World, lines []ledger.Line) {
	for name, o := range w.Observed {
		if o.Dead && ledger.ClosedSince(lines, name) {
			o.Closed = true
			w.Observed[name] = o
		}
	}
}

// held is what fl's launcher holds. A launcher this build does not run
// (Superset, claude) has started nothing, so it holds nothing: what
// runs by hand is in Claude's own list, which the plan leaves, and each start
// says the command it would have run.
func (fl *crew) held(ctx context.Context) ([]spec.Handle, error) {
	h, err := fl.l.List(ctx, fl.f.Project)
	if errors.Is(err, spec.ErrNotRun) || errors.Is(err, spec.ErrNotBuilt) {
		return nil, nil
	}
	return h, err
}

// countMachine counts every project's skein sessions, for the machine cap.
func (fl *crew) countMachine(ctx context.Context, w *plan.World) {
	al, ok := spec.RoleOf[spec.AllLister](fl.l)
	if !ok {
		w.Fleet.MachineUnread = fmt.Sprintf("the %s launcher cannot list other projects' sessions", fl.l.Name())
		return
	}
	all, err := al.ListAll(ctx)
	if err != nil {
		w.Fleet.MachineUnread = err.Error()
		return
	}
	for _, s := range all {
		if o, mine := w.Observed[s.Handle.Agent]; s.Project == fl.f.Project && mine && o.Dead {
			continue
		}
		w.Fleet.Machine++
		w.Fleet.MachineBy[s.Project]++
	}
}

// observeStates puts Claude's own state on each agent, and the session a
// resume would pick up: the binding's, or the id skein minted. An agent
// skein started that has no session record is read from its pane, as
// status reads it: one whose launcher holds nothing of it stopped,
// though Claude's list last had it at the trust dialog. listErr is the
// launcher's, listing what it holds.
func (fl *crew) observeStates(ctx context.Context, w *plan.World, listErr error) {
	l := sessions(ctx, fl.homes)
	r := statusRead{dirs: fl.dirs}.report(fl.f, l.Reads)
	if len(fl.homes) == 0 || (len(l.Reads) == 0 && allUnread(l.Unread, fl.homes)) {
		for i := range r.Agents {
			r.Agents[i].State, r.Agents[i].Why = string(contract.Unknown), "no config home could be read: "+strings.Join(l.Unread, "; ")
		}
	}
	for _, a := range panesToRead(&r) {
		hold, err := paneOf(w.Observed[a.Name], listErr)
		markPane(a, hold, err)
	}
	w.NoList = strings.Join(l.NoList, "; ")
	blind(&r, l.NoList)
	fl.report, fl.reads = r, l.Reads
	for _, a := range r.Agents {
		o := w.Observed[a.Name]
		o.State = contract.State(a.State)
		if o.Why == "" {
			o.Why = a.Why
		}
		var tx string
		if b, err := bound.Read(fl.dirs, fl.f.Project, a.Name); err == nil && b.SessionID != "" {
			o.Session, tx = b.SessionID, b.Transcript
			o.Home, o.BoundTranscript = b.Home, b.Transcript
			if b.Source == bound.SourceAdoptClosed {
				o.Transcript = b.Transcript
			}
		} else if s, err := readLaunched(fl.dirs, fl.f.Project, a.Name); err == nil {
			o.Session = s
		}
		if o.Session != "" {
			o.Conversation = fl.conversation(a.Name, o.Session, tx)
			o.InHome = fl.inHome(a.Name, o.Session)
			o.BoundSize = fl.sizeIn(o.Home, o.Session)
			var unread []string
			o.Holding, unread = state.HoldersRead(l.Reads, o.Session, proc.Alive)
			o.HoldersUnread = strings.Join(unread, "; ")
			if b, err := bound.Read(fl.dirs, fl.f.Project, a.Name); err == nil && b.PID != nil {
				o.OwnPID = *b.PID
			}
		}
		o.Adopted = a.Adopted && !o.Held && !o.Dead
		o.Several = a.several
		o.BoundRuns = a.boundRuns
		o.AdoptedDown = a.adoptedDown
		o.IdleSince = a.idleSince
		fl.standingDown(&o, a.Name)
		w.Observed[a.Name] = o
		if !o.Held && !o.Dead && o.State.Running() {
			// A session no launcher of skein's holds still takes a seat:
			// the plan leaves it, and the cap counts it.
			fl.countOutside(w, a.Name)
		}
	}
}

// paneOf is what the launcher said of an agent's pane, as read observed
// it: held, gone with its exit, or gone where it holds nothing of it.
func paneOf(o plan.Observed, listErr error) (spec.Holding, error) {
	switch {
	case listErr != nil:
		return spec.Holding{}, listErr
	case o.Held && o.State == contract.Unknown:
		return spec.Holding{}, errors.New(o.Why)
	case o.Held:
		return spec.Holding{Is: spec.HoldHeld}, nil
	}
	return spec.Holding{Is: spec.HoldGone, Exit: o.Exit}, nil
}

// standingDown reads agent's stand-down request into o: settled,
// idle at its prompt with the request delivered; or refused over unsaved
// work since it last went idle, so it is not asked again until it works.
func (fl *crew) standingDown(o *plan.Observed, agent string) {
	r, err := standdown.Read(fl.dirs, fl.f.Project, agent)
	if err != nil {
		return
	}
	o.Settled = o.Held && o.State == contract.Idle && standdown.Delivered(fl.dirs, fl.f.Project, agent, r)
	if at := standdown.RefusedAt(fl.dirs, fl.f.Project, agent, r); !at.IsZero() {
		o.Refusal = true
		o.StoodDownRefused = o.IdleSince.IsZero() || !at.Before(o.IdleSince)
	}
}

// countOutside counts agent, running outside the launcher, against the
// project's cap, its kind's max and its team's share.
func (fl *crew) countOutside(w *plan.World, agent string) {
	w.Fleet.Running++
	for _, a := range fl.agents {
		if a.Name != agent {
			continue
		}
		w.Fleet.ByKind[a.Kind]++
		if a.Team != "" {
			w.Fleet.ByTeam[a.Team]++
		}
	}
}
