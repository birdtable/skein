package cmd

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/bareclone"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/talk"
)

// readStatus is ReadStatus for a loaded roster, with the homes it read.
func (sr statusRead) readStatus(ctx context.Context, f *roster.Formation) (StatusReport, []spec.Home, int) {
	found, homes, unread, err := machineHomesIn(ctx, sr.dirs)
	if err != nil {
		return StatusReport{}, nil, ending.As(ending.Failed, ui.Die("could not find Claude's config home: %v", err))
	}
	l := sessions(ctx, homes)
	unread = append(unread, l.Unread...)
	if ctx.Err() != nil { // cut off (readLive): what is unread is the cut's, and no one is told
		return StatusReport{}, nil, ending.Code(ending.Failed)
	}
	if len(homes) == 0 || (len(l.Reads) == 0 && allUnread(l.Unread, homes)) {
		return StatusReport{}, nil, ending.As(ending.Failed, ui.Die("no config home could be read: %s", strings.Join(unread, "; ")))
	}
	r := sr.report(ctx, f, l.Reads)
	r.Unread = append(unread, r.withHooks(sr.markEngine(ctx, f, sr.channel(len(f.Agents)+len(f.Kinds), f.Notify.TellsNoPerson()), &r))...)
	r.Sync = slices.Concat(fetchFailuresOf(cloneDirs(sr.dirs, f)), bareclone.Lines(ctx, GitWrite, cloneDirs(sr.dirs, f)))
	r.Tiers = f.NoTiers()
	var unreadLag string
	if r.Roster, unreadLag = rosterStated(ctx, sr.dirs, f); unreadLag != "" {
		r.Unread = append(r.Unread, rosterUnread(unreadLag))
	}
	blind(&r, l.NoList)
	if err := markAsleep(f, &r); err != nil {
		r.Unread = append(r.Unread, "the stops that keep agents off: "+err.Error())
	}
	for i := range r.Agents {
		r.Agents[i].Account, r.Agents[i].Note, r.Agents[i].limitUntil = accountOf(found, r.Agents[i].Home, r.Agents[i].Note, fleetNow())
	}
	markTalking(f, &r, fleetNow())
	readContexts(ctx, f, &r, homes, fleetNow(), contextLimits(r.dirs, f))
	return r, homes, 0
}

// markTalking notes each running agent the operator has focused on, "with you
// since 10:52Z until 11:22Z": the first place a lead looks before a park
// Turns that cannot be read are noted the same way.
func markTalking(f *roster.Formation, r *StatusReport, now time.Time) {
	win, ok := f.TalkWindow()
	if !ok {
		return
	}
	var names []string
	for _, a := range r.Agents {
		if contract.State(a.State).Running() {
			names = append(names, a.Name)
		}
	}
	for name, st := range talk.ReadAll(r.dirs, f.Project, names, now, win) {
		for i := range r.Agents {
			if r.Agents[i].Name == name {
				r.Agents[i].Note = strings.TrimPrefix(strings.Join([]string{r.Agents[i].Note, st.Reason()}, "; "), "; ")
			}
		}
	}
}

// markAsleep notes each agent an idle stand-down holds and that no longer
// runs: asleep, until start wakes it; and each a park holds: parked,
// until start resumes it.
func markAsleep(f *roster.Formation, r *StatusReport) error {
	holds, err := holdsOf(r.dirs, f.Project).ReadStopped()
	if err != nil {
		return err
	}
	for i := range r.Agents {
		a := &r.Agents[i]
		h, ok := holds[a.Name]
		if ok && h.Reason == plan.Asleep && contract.State(a.State).Running() {
			// asked to stand down and still up: the hook has read nothing yet
			a.Note = strings.TrimPrefix(a.Note+"; "+plan.UnreadWords(f, a.Name, h.At, fleetNow()), "; ")
			continue
		}
		if !ok || contract.State(a.State).Running() || a.State == string(contract.Unknown) && !a.gone {
			continue
		}
		said := plan.HoldNote(h, a.Name)
		if since := a.downSince(); h.For == plan.WasOff && since != "" {
			said += "; " + since // a fleet's stop found it off: since when is the row's
		}
		// the hold's words replace the note, never the notes it holds
		a.Note = lifecycle.WithHeld(said, lifecycle.HeldFor(r.dirs, f.Project, a.Name, fleetNow()))
	}
	return nil
}

// readContexts fills each agent's context and its rise as skein-engine reads
// them from its transcripts; with no answer every one is unread, never 0. A
// report read of some agents (of) asks for those, and keeps the rest's.
func readContexts(ctx context.Context, f *roster.Formation, r *StatusReport, homes []spec.Home, now time.Time, limits map[string]statusread.ContextLimit) {
	cands := r.cands
	if cands == nil {
		cands, _ = candidates(ctx, r.dirs, f)
	}
	q := spec.ContextsAsk{Project: f.Project, At: now, Homes: statusread.HomeDirs(homes), Agents: contextAsks(r, cands, limits)}
	skip := func(name string) bool { return len(r.of) > 0 && !slices.Contains(r.of, name) }
	q.Agents = slices.DeleteFunc(q.Agents, func(a spec.ContextAsk) bool { return skip(a.Agent) })
	got, unread := statusread.Contexts(ctx, EngineReads, r.dirs.State, q)
	for i := range r.Agents {
		if skip(r.Agents[i].Name) {
			continue
		}
		r.Agents[i].contextWhy = cmp.Or(got[r.Agents[i].Name].Unread, strings.Join(unread, "; "), "no transcript of it was found")
		r.Agents[i].Context, r.Agents[i].ContextRise = got[r.Agents[i].Name].Context, riseOf(r.Agents[i].State, got[r.Agents[i].Name].Rise)
	}
	r.Unread = append(r.Unread, unread...)
}

// riseOf is rise as an agent in state has it: an idle one's context has
// stopped rising, whatever slope the replies in the window still make. Its
// warning stands.
func riseOf(state string, rise *spec.ContextRise) *spec.ContextRise {
	if rise == nil || state != string(contract.Idle) {
		return rise
	}
	still := *rise
	still.PerMinute = 0
	return &still
}

// contextAsks is each agent's ask for its context, its candidates found by
// agent and the sessions every agent holds indexed once, so it grows with
// the roster, not with its square.
func contextAsks(r *StatusReport, cands []contract.Candidate, limits map[string]statusread.ContextLimit) []spec.ContextAsk {
	sessions := make(map[string]string, len(r.Agents))
	for _, a := range r.Agents {
		sessions[a.Name] = a.Session
	}
	index := statusread.NewSessionIndex(sessions, cands)
	byAgent := make(map[string][]contract.Candidate, len(r.Agents))
	for _, c := range cands {
		if c.Dir != "" {
			byAgent[c.Agent] = append(byAgent[c.Agent], c)
		}
	}
	var asks []spec.ContextAsk
	for _, a := range r.Agents {
		for _, c := range byAgent[a.Name] {
			asks = append(asks, statusread.ContextAskOf(c, a.Session, index.Others(a.Name), limits[a.Name]))
		}
	}
	return asks
}

// blind marks r when a home's own list could not be read: NoList says
// why, and an agent no live record speaks for is unknown with that
// reason, never not running. A live record's state stands: the records
// are R5's word when the list is silent. Status ends failed on it, unread.
func blind(r *StatusReport, noList []string) {
	if len(noList) == 0 {
		return
	}
	r.NoList = "claude's session list is unread: " + strings.Join(noList, "; ")
	nothing := observe.Derive(observed.Agent{}, observed.Project{}, nil, statusread.StatusDrift())
	for i := range r.Agents {
		a := &r.Agents[i]
		switch {
		case contract.State(a.State).Running():
		case a.State == string(contract.Unknown) && a.Why != nothing.Why && !a.gone:
			// Its own reason, such as a record that could not be read, is
			// the nearer one.
		default:
			// A session the list would have named may run, so none is gone.
			a.State, a.Why, a.gone = string(contract.Unknown), r.NoList, false
		}
	}
}
