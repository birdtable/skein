package cmd

import (
	"context"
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
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
)

// read fills fl.agents and fl.world from the roster, the launcher and
// Claude's own list. Nothing it reads changes anything.
func (fl *crew) read(ctx context.Context) {
	f, t := fl.Roster, fl.Tree
	w := plan.World{Project: f.Project, Observed: map[string]plan.Observed{}, Since: map[string]time.Time{},
		Fleet: guard.Fleet{ByTeam: map[string]int{}, ByKind: map[string]int{}, MachineBy: map[string]int{}}}
	fl.Agents = nil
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
		b, err := bound.Read(fl.Dirs, f.Project, a.Name)
		adopted := err == nil && b.Source == SourceAdopt
		fl.Agents = append(fl.Agents, fl.Counted(commandBound(plan.Agent{Name: a.Name, Kind: e.Kind, Team: a.Team, Parent: parent, Index: i, Effective: e, //nolint:contextcheck // a held note's sweep makes its own context, as its read always has
			OnDemand: a.OnDemand(), Adopted: adopted}, b, err)))
	}
	if err := fl.HoldStopped(); err != nil { //nolint:contextcheck // the sweep under it bounds its own ticket reads
		w.Unread = "the stops that hold agents down: " + err.Error()
	}
	held, listErr := fl.Held(ctx)
	if listErr != nil {
		w.Unread = fmt.Sprintf("the %s launcher could not list what it holds: %v", fl.Launcher.Name(), listErr)
	}
	roster := map[string]bool{}
	for _, a := range fl.Agents {
		roster[a.Name] = true
	}
	for i, s := range fl.States(ctx, held) {
		h, hold, err := held[i], s.Hold, s.Err
		o := plan.Observed{Handle: h}
		switch {
		case err != nil || hold.Is == spec.HoldUnread:
			o.Held, o.State, o.Why = true, contract.Unknown, fmt.Sprintf("the launcher could not say whether it still runs: %v", err)
		case hold.Is == spec.HoldHeld:
			o.Held = true
		default:
			o.Dead, o.Exit, o.Kept = true, hold.Exit, lifecycle.Kept(fl.Launcher, h.Launcher)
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
				in, _ := readInstance(fl.Dirs, f.Project, h.Agent)
				tm = in.Team
				fl.Agents = append(fl.Agents, plan.Agent{Name: h.Agent, Kind: kind, Team: tm, Parent: in.Parent, Instance: true,
					Effective: config.Effective{Project: f.Project, Agent: h.Agent, Kind: kind}})
			}
		} else {
			for _, a := range fl.Agents {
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
	fl.CountMachine(ctx, &w)
	fl.observeStates(ctx, &w, listErr)
	if lines, _, err := ledger.Read(fl.Dirs, f.Project); err == nil {
		w.Since = ledger.QueuedSince(lines)
		loop.MarkClosed(&w, logLines(lines))
		loop.MarkFresh(fl.Agents, logLines(lines))
		loop.MarkQueuedAccount(fl.Agents, logLines(lines))
	}
	fl.MarkWithYou()
	fl.MarkPastLimit()
	fl.MarkAccount()
	w.Agents = fl.Agents
	w.Pick = fl.found.Account
	fl.World = w
	fl.observeEnds(context.WithoutCancel(ctx), &fl.World) // a cancelled read still reads the tickets' states, as it always did
	fl.observeCrash(&fl.World)
}

// commandBound is ag on the home a command put it on, while its binding b (read
// without err) says so: its restarts stay there until a stop ends it.
func commandBound(ag plan.Agent, b bound.Binding, err error) plan.Agent {
	if err == nil && b.AccountBy == bound.AccountByCommand && b.Home != "" {
		ag.Account, ag.AccountBy, ag.AccountBound = b.Home, bound.AccountByCommand, true
	}
	return ag
}

// observeStates puts Claude's own state on each agent, and the session a
// resume would pick up: the binding's, or the id skein minted. An agent
// skein started that has no session record is read from its pane, as
// status reads it: one whose launcher holds nothing of it stopped,
// though Claude's list last had it at the trust dialog. listErr is the
// launcher's, listing what it holds.
func (fl *crew) observeStates(ctx context.Context, w *plan.World, listErr error) {
	l := sessions(ctx, fl.Homes)
	r := statusRead{dirs: fl.Dirs}.report(fl.Roster, l.Reads)
	if len(fl.Homes) == 0 || (len(l.Reads) == 0 && allUnread(l.Unread, fl.Homes)) {
		for i := range r.Agents {
			r.Agents[i].State, r.Agents[i].Why = string(contract.Unknown), "no config home could be read: "+strings.Join(l.Unread, "; ")
		}
	}
	for _, a := range panesToRead(&r) {
		hold, err := loop.PaneOf(w.Observed[a.Name], listErr)
		markPane(a, hold, err)
	}
	w.NoList = strings.Join(l.NoList, "; ")
	blind(&r, l.NoList)
	fl.report, fl.Reads = r, l.Reads
	for _, a := range r.Agents {
		o := w.Observed[a.Name]
		o.State = contract.State(a.State)
		if o.Why == "" {
			o.Why = a.Why
		}
		var tx string
		if b, err := bound.Read(fl.Dirs, fl.Roster.Project, a.Name); err == nil && b.SessionID != "" {
			o.Session, tx = b.SessionID, b.Transcript
			o.Home, o.BoundTranscript = b.Home, b.Transcript
			if b.Source == bound.SourceAdoptClosed {
				o.Transcript = b.Transcript
			}
		} else if s, err := readLaunched(fl.Dirs, fl.Roster.Project, a.Name); err == nil {
			o.Session = s
		}
		if o.Session != "" {
			o.Conversation = fl.Conversation(a.Name, o.Session, tx)
			o.InHome = fl.InHome(a.Name, o.Session)
			o.BoundSize = fl.sizeIn(o.Home, o.Session)
			var unread []string
			o.Holding, unread = state.HoldersRead(l.Reads, o.Session, proc.Alive)
			o.HoldersUnread = strings.Join(unread, "; ")
			if b, err := bound.Read(fl.Dirs, fl.Roster.Project, a.Name); err == nil && b.PID != nil {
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
			fl.CountOutside(w, a.Name)
		}
	}
}

// logLines is the ledger as read, as the loop asks of it.
type logLines []ledger.Line

func (l logLines) Closed(agent string) bool    { return ledger.ClosedSince(l, agent) }
func (l logLines) Fresh(agent string) bool     { return ledger.FreshAsked(l, agent) }
func (l logLines) Account(agent string) string { return ledger.AccountAsked(l, agent) }

// standingDown reads agent's stand-down request and puts it on o.
func (fl *crew) standingDown(o *plan.Observed, agent string) {
	r, err := standdown.Read(fl.Dirs, fl.Roster.Project, agent)
	if err != nil {
		return
	}
	fl.StandingDown(o, loop.StandDown{
		Delivered: func() bool { return standdown.Delivered(fl.Dirs, fl.Roster.Project, agent, r) },
		RefusedAt: standdown.RefusedAt(fl.Dirs, fl.Roster.Project, agent, r),
	})
}
