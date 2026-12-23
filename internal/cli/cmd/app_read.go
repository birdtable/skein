package cmd

// The app's reading of what runs in each fleet and what needs a person,
// through Skein Web's own reader, which prints nothing.

import (
	"cmp"
	"context"
	"slices"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// count fills each fleet's counts from the view's home, or says why not.
func (s *appSource) count(ctx context.Context, w *tui.World) {
	rd, err := s.reader()
	if err != nil {
		for i := range w.Fleets {
			w.Fleets[i].Why = err.Error()
		}
		return
	}
	h, agents, err := rd.HomeAndAgents(ctx)
	if err != nil {
		for i := range w.Fleets {
			w.Fleets[i].Why = err.Error()
		}
		return
	}
	fill(w, h)
	for i := range w.Fleets {
		w.Fleets[i].Runs, w.Fleets[i].DownNames = runsOf(agents[w.Fleets[i].Name])
		w.Fleets[i].Members = membersOf(agents[w.Fleets[i].Name])
		s.fell(ctx, &w.Fleets[i])
		s.off(ctx, &w.Fleets[i], agents[w.Fleets[i].Name], h.NeedsYou)
	}
	if EngineLooks != nil {
		if ks, err := EngineLooks(s.d.State).Keeping(ctx); err == nil {
			keepsOf(w, ks, s.handed(ctx))
		}
	}
}

// membersOf is the declared ones of agents as the tree draws them, which says
// nothing of when skein last started one.
func membersOf(agents []api.Agent) []tui.Member {
	var out []tui.Member
	for _, a := range agents {
		if a.Kind == declaredKind {
			out = append(out, memberOf(a, time.Time{}))
		}
	}
	return out
}

// fell puts in f when its one agent that is down ended, by the Engine's row of
// it: unread, it stays zero (R5).
func (s *appSource) fell(ctx context.Context, f *tui.Fleet) {
	if len(f.DownNames) != 1 || EngineReads == nil {
		return
	}
	rows, err := EngineReads(s.d.State).AgentStates(ctx, f.Name)
	if err != nil {
		return
	}
	for _, r := range rows {
		if r.Agent == f.DownNames[0] && r.State == spec.AgentStopped {
			f.DownAt = r.Since
		}
	}
}

// off says which of f's agents a person paused or stopped, where a start of
// the fleet has any to act on.
func (s *appSource) off(ctx context.Context, f *tui.Fleet, agents []api.Agent, needs []api.NeedsYou) {
	idle := f.Running == 0 && f.Off > 0
	if !f.Read || !idle && f.Queued == 0 {
		return
	}
	holds, err := holdsOf(s.d, f.Name).ReadStoppedIn(ctx)
	if err != nil {
		return // holds unread: the row offers the start, whose own end says who is paused
	}
	if idle {
		f.OnlyPaused = onlyPaused(agents, holds)
	}
	f.Waits = leadsOff(agents, holds, needs, f.Name)
}

// onlyPaused is how many of agents, none of which runs, are paused, where a
// start of the fleet would start none of them: the others stood down idle or
// are on demand. It is 0 where it would start one.
func onlyPaused(agents []api.Agent, holds map[string]plan.Stop) int {
	n := 0
	for _, a := range agents {
		h := holds[a.Name]
		switch {
		case h.For == plan.EngineStop, h.For == plan.AskedBack:
			return 0 // the fleet's start brings it back
		case a.Standing() == api.StandingOff && h.Reason == plan.Parked:
			n++
		case a.Standing() == api.StandingOff && (a.Desired == "on demand" || h.Reason == plan.Asleep && h.For != plan.NotAsked):
		default:
			return 0
		}
	}
	return n
}

// leadsOff is the leads of agents that a person paused or stopped, each with
// how many queued agents wait for it, in the roster's order. One a guard holds
// is with needs, and is left out; so is a lead skein put away itself, or that
// a start of the fleet brings back.
func leadsOff(agents []api.Agent, holds map[string]plan.Stop, needs []api.NeedsYou, fleet string) []tui.LeadOff {
	var out []tui.LeadOff
	for _, lead := range agents {
		how := map[string]string{plan.Parked: "paused", "": "stopped"}[holds[lead.Name].Reason]
		if h, held := holds[lead.Name]; !held || how == "" || h.For != "" || h.By == plan.BySkein ||
			lead.Kind != declaredKind || lead.Standing() == api.StandingRunning || lead.Standing() == api.StandingQueued {
			continue
		}
		n := 0
		for _, a := range agents {
			blocked := slices.ContainsFunc(needs, func(x api.NeedsYou) bool {
				return x.Project == fleet && x.Agent == a.Name && x.Kind == string(contract.NeedGuard)
			})
			if a.Kind == declaredKind && a.Lead() == lead.Name && a.Standing() == api.StandingQueued && !blocked {
				n++
			}
		}
		if n > 0 {
			out = append(out, tui.LeadOff{Lead: lead.Name, How: how, N: n})
		}
	}
	return out
}

// runsOf is those of agents that run, and the names of those that fell.
func runsOf(agents []api.Agent) (runs []tui.AtWork, down []string) {
	for _, a := range agents {
		switch a.Standing() {
		case api.StandingRunning:
			runs = append(runs, tui.AtWork{Agent: a.Name, State: a.State, Since: a.Since})
		case api.StandingDown:
			down = append(down, a.Name)
		default:
		}
	}
	return runs, down
}

// keepsOf puts in each fleet of w whether skein starts its queued agents by
// itself, from the Engine's keeping states ks. One not in them was never
// handed to the Engine where handed, its list of fleets, says so, and is
// unread otherwise: just handed over, or the list not read (R5).
func keepsOf(w *tui.World, ks []spec.Keeping, handed func(string) tui.Keeps) {
	for i := range w.Fleets {
		f := &w.Fleets[i]
		f.Keeps = handed(f.Name)
		for _, k := range ks {
			switch {
			case k.Fleet != f.Name:
			case k.State == spec.KeepingKept, k.State == spec.KeepingHeld && k.Acting: // the second starts again by itself
				f.Keeps, f.Ends = tui.KeepsYes, k.Ends
			case k.State == spec.KeepingHeld:
				f.Keeps, f.Ends, f.StoppedAt = tui.KeepsStopped, k.Ends, k.Since
			default:
				f.Keeps = tui.KeepsUnread
			}
		}
	}
}

// handed is what the Engine's list of fleets says of one that has no keeping
// state: never handed over, or unread.
func (s *appSource) handed(ctx context.Context) func(string) tui.Keeps {
	var listed []spec.Fleet
	list, err := fleets(s.d)
	if err == nil {
		listed, err = list.Read(ctx)
	}
	return func(name string) tui.Keeps {
		if err != nil || slices.ContainsFunc(listed, func(f spec.Fleet) bool { return f.Name == name }) {
			return tui.KeepsUnread
		}
		return tui.KeepsNot
	}
}

// fill puts home's counts and needs in w. A fleet home did not read, or none
// of whose agents' states it read, stays unread with why, never 0 (R5).
func fill(w *tui.World, h api.Home) {
	w.At = h.At
	for _, n := range h.NeedsYou {
		w.Needs = append(w.Needs, needOf(n))
	}
	tui.SortNeeds(w.Needs)
	blocked := map[string]int{}
	for _, n := range h.NeedsYou {
		if n.Kind == string(contract.NeedGuard) {
			blocked[n.Project]++
		}
	}
	read := map[string]api.ProjectSummary{}
	for _, p := range h.Projects {
		if p.Working != nil {
			read[p.Name] = p
		}
	}
	for i := range w.Fleets {
		f := &w.Fleets[i]
		if p, ok := read[f.Name]; ok {
			f.Agents, f.Running, f.NeedsYou, f.Down, f.Read = p.Total, p.Running, p.NeedsYou, p.Failed, true
			if p.Unread != nil {
				f.Unread = *p.Unread
			}
			if p.Queued != nil && p.Off != nil {
				f.Queued, f.Off, f.Blocked = *p.Queued, *p.Off, blocked[f.Name]
			}
			continue
		}
		f.Why = cmp.Or(f.Why, "what its agents do was not read")
	}
}

// needOf is n as the app lists it, its short headline before its longer words,
// then what to do about it. A need of no fleet is this computer's.
func needOf(n api.NeedsYou) tui.Need {
	reason := cmp.Or(n.Headline, n.What)
	if do := needDoes[contract.Need(n.Kind)]; do != "" {
		reason += ": " + do
	}
	verb := ""
	if n.Agent != "" { // a need of no agent has no session to go into
		verb = needVerbs[contract.Need(n.Kind)]
	}
	return tui.Need{Fleet: cmp.Or(n.Project, "this computer"), Agent: cmp.Or(n.Agent, n.Title), Reason: reason, Since: n.Since, Verb: verb}
}

// answerThere is what a person does where only the agent's own session takes
// the answer.
const answerThere = "answer in its session"

// needDoes is what a person does about each need whose own words don't say.
var needDoes = map[contract.Need]string{ //nolint:gochecknoglobals // a fixed table, read by needOf
	contract.NeedPermission: answerThere,
	contract.NeedQuestion:   answerThere,
	contract.NeedLogin:      answerThere,
	contract.NeedStalled:    "nudge it or look",
}

// needVerbs is what ↵ does about each need an agent has.
var needVerbs = map[contract.Need]string{ //nolint:gochecknoglobals // a fixed table, read by needOf
	contract.NeedPermission: tui.VerbAnswer,
	contract.NeedQuestion:   tui.VerbAnswer,
	contract.NeedLogin:      tui.VerbAnswer,
	contract.NeedStandDown:  tui.VerbTalk,
	contract.NeedStalled:    tui.VerbOpen,
	contract.NeedGuard:      tui.VerbStart,
}

// warnings is the settings warnings of the roster at file, those skein check
// prints, each by its file and words, or why they could not be read.
func (s *appSource) warnings(file string) (names []string, unread string) {
	mp, err := machine.ConfigPath(s.d)
	if err != nil {
		return nil, err.Error()
	}
	t, err := rostertree.LoadKept(rostertree.Paths{Roster: file, Machine: mp, Dirs: s.d})
	if err != nil {
		return nil, err.Error()
	}
	for _, w := range append(t.Warnings(), plan.RoomWarnings(t)...) {
		names = append(names, w.File+": "+w.Msg)
	}
	return names, ""
}
