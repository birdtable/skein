package loop

// The read a round plans from: the roster's agents, what the launcher holds
// of them and each one's state, with the Host's readings handed in.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A Bound is what an agent's binding records, as a read asks of it.
type Bound struct {
	Session, Transcript, Home string
	// Account is the label of the account the session ran on at its start,
	// "" where the launch said none.
	Account string
	// CommandHome is the home a command put the agent on, "" for none, and
	// By the binding's word for that.
	CommandHome, By string
	// PID is the binding's own process, nil where none is recorded, and
	// PIDStart when it started, "" where that was not.
	PID      *int
	PIDStart string
	// Adopted is a binding adopt wrote, and Closed one it wrote of a session
	// already closed.
	Adopted, Closed bool
}

// A Seen is the reading of one roster agent's state.
type Seen struct {
	Name, State, Why, Note, Session          string
	Adopted, Several, BoundRuns, AdoptedDown bool
	// Gone is plan.Observed's.
	Gone bool
	// Busy is plan.Observed's.
	Busy      bool
	IdleSince time.Time
	// Job and JobEnded are plan.Observed's.
	Job      string
	JobEnded time.Time
}

// A Listing is the runtime's sessions as read, and each roster agent's state
// from them.
type Listing struct {
	Agents []Seen
	Reads  []spec.SessionRead
	// NoList is why the runtime's own session list could not be read.
	NoList []string
	// Partial is what a listing read only in part, its hook events or a
	// status source, "" where it read them whole: a world read from one
	// read in part is never kept (R5).
	Partial string
}

// PartOf is a listing's Partial: what of its hook events (hooks) and its
// status sources (unread) was left unread, "" where neither was.
func PartOf(hooks string, unread []string) string {
	if hooks != "" {
		unread = append([]string{hooks}, unread...)
	}
	return strings.Join(unread, "; ")
}

// A Log is the log of past actions, read once.
type Log interface {
	Asked
	// QueuedSince is, by agent, when its queued start began to wait.
	QueuedSince() map[string]time.Time
	// Ending is whether skein asked the agent's last run to stand down, and
	// whether that run ended by itself.
	Ending(agent string) (asked, finished bool)
	// Runs is when the agent was last started, zero for never, and when
	// each of its runs that skein did not end began, for the restart bound.
	Runs(agent string) plan.Runs
}

// Host is what a read takes from the machine for one project. Nothing it
// does changes anything on it.
type Host interface {
	Records
	Runs
	// Pick is the account a start pinned to pin runs on.
	Pick(pin string) (spec.Account, error)
	// Boot is when the machine booted, nil where unread, and what of the
	// machine was not read.
	Boot() (*time.Time, []string)
}

// Records are what skein wrote down of the agents.
type Records interface {
	Bound(agent string) (Bound, error)
	// Instance is a running name the roster does not declare, where it is an
	// instance of a declared kind.
	Instance(name string) (plan.Agent, bool)
	// Launched is the session id skein minted at the agent's last start:
	// an error wrapping fs.ErrNotExist where it minted none.
	Launched(agent string) (string, error)
	StandDown(agent string) (StandDown, error)
	// Log reads the log of past actions.
	Log() (Log, error)
}

// Runs are what the runtime holds of the agents' sessions.
type Runs interface {
	// Listing reads the runtime's sessions and each roster agent's state,
	// an agent with no record from its pane, as observed holds it. listErr is
	// the launcher's, listing what it holds.
	Listing(ctx context.Context, observed map[string]plan.Observed, listErr error) Listing
	// Size is the size of session's transcript under home, read when asked.
	Size(home, session string) func() int64
	// Holders puts on o the live processes that hold its session.
	Holders(o *plan.Observed, reads []spec.SessionRead)
	// Cleared is whether the agent's last session start was a clear.
	Cleared(agent string) bool
	// LastContext is the context agent's session had at its last reply.
	LastContext(agent string) (int64, bool)
}

// Read fills c.Agents and c.World from the roster, the launcher and the
// runtime's own list. Nothing it reads changes anything.
func (c *Crew) Read(ctx context.Context, h Host) {
	defer c.readNotesOnce()()
	SeedFromKept(ctx, c.Dirs, c.Roster.Project)
	w, team := c.begin(ctx, h)
	held, all, listErr := c.listOnce(ctx)
	if listErr != nil {
		w.Unread = c.unlisted(listErr)
	}
	c.countHeld(ctx, &w, h, held, team)
	if all != nil {
		c.countAll(&w, all.list, all.err)
	} else {
		c.CountMachine(ctx, &w)
	}
	c.observeStates(ctx, &w, h, listErr)
	c.finish(ctx, &w, h)
	c.observeEnds(&c.World, h)
	c.keepEnds(c.observeCrash(&c.World, h))
	c.observeLive(context.WithoutCancel(ctx), &c.World, h) // its reads, of rows and at most a few folders, are bounded
	c.ReadAt = c.now()
	c.KeepRead()
}

// unlisted is why a world is unread where the launcher's list failed.
func (c *Crew) unlisted(err error) string {
	return fmt.Sprintf("the %s launcher could not list what it holds: %v", c.Launcher.Name(), err)
}

// now is c's clock, the machine's where c has none.
func (c *Crew) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

// begin is a read's start, what costs little: the world of the roster's
// agents, each by its config and binding, with the stops that hold them,
// and each agent's team.
func (c *Crew) begin(ctx context.Context, h Host) (plan.World, map[string]string) {
	f, t := c.Roster, c.Tree
	w := plan.World{Project: f.Project, Observed: map[string]plan.Observed{}, Since: map[string]time.Time{}}
	w.Fleet.ByTeam, w.Fleet.ByKind, w.Fleet.MachineBy = map[string]int{}, map[string]int{}, map[string]int{}
	c.Agents = nil
	team := map[string]string{}
	for i, a := range f.Agents {
		e, err := t.Resolve(a.Name)
		if err != nil {
			w.Unread = "the config of " + a.Name + ": " + err.Error()
			break
		}
		parent := a.ReportsTo
		if parent == domainroster.Operator {
			parent = ""
		}
		team[a.Name] = a.Team
		b, err := h.Bound(a.Name)
		c.Agents = append(c.Agents, c.Counted(ctx, commandBound(plan.Agent{Name: a.Name, Kind: e.Kind, Team: a.Team, Parent: parent, Index: i, Effective: e,
			OnDemand: a.OnDemand(), Adopted: err == nil && b.Adopted}, b, err)))
	}
	switch err := c.HoldStopped(ctx); {
	case err != nil && c.LedgerLater: // the Engine a dry run would start keeps them too
		w.NoLedger, w.LedgerLater = err.Error(), true
	case err != nil:
		w.Unread = "the stops that keep agents off: " + err.Error()
	}
	return w, team
}

// finish is a read's end, what costs little: the ledger's marks and the
// agents' own, and w kept as the crew's world.
func (c *Crew) finish(ctx context.Context, w *plan.World, h Host) {
	f := c.Roster
	c.markFromLog(w, h)
	c.markLaunching(w)
	c.MarkWithYou(ctx)
	c.MarkPastLimit()
	c.MarkAccount()
	w.Agents = c.Agents
	w.Pick = h.Pick
	if n, ok := h.(interface{ NoRelink() bool }); ok {
		w.NoRelink = n.NoRelink()
	}
	if m, ok := h.(interface{ MovesApproved() bool }); ok {
		w.MovesApproved = m.MovesApproved()
	}
	w.Rounds = c.Watching || c.Handed
	w.Sweep.Restart, w.Sweep.After = f.SweepRestart()
	w.Sweep.Max, w.Sweep.Window, w.Sweep.Gap = f.RestartBound()
	c.World = *w
}

// markFromLog marks w and the agents with what the ledger holds. It says who
// a person stopped and what waits, so a round that cannot read it starts
// nothing and says why (R4). What runs was still read.
func (c *Crew) markFromLog(w *plan.World, h Records) {
	log, err := h.Log()
	if err != nil {
		w.NoLedger, w.LedgerLater = err.Error(), c.LedgerLater
		return
	}
	c.log = log
	w.Since = log.QueuedSince()
	MarkClosed(w, log)
	MarkRelinked(w, log)
	MarkFresh(c.Agents, log)
	MarkQueuedAccount(c.Agents, log)
}

// countHeld observes what the launcher holds, adds each running instance to
// the agents, and counts the running ones by kind and team.
func (c *Crew) countHeld(ctx context.Context, w *plan.World, host Host, held []spec.Handle, team map[string]string) {
	roster := map[string]bool{}
	for _, a := range c.Agents {
		roster[a.Name] = true
	}
	for i, s := range c.States(ctx, held) {
		h, o := held[i], c.observedAs(held[i], s)
		w.Observed[h.Agent] = o
		if o.Dead {
			continue
		}
		w.Fleet.Running++
		kind, tm := h.Agent, team[h.Agent]
		if !roster[h.Agent] {
			if in, ok := host.Instance(h.Agent); ok {
				kind, tm = in.Kind, in.Team
				c.Agents = append(c.Agents, in)
			}
		} else {
			for _, a := range c.Agents {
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
}

// observedAs is the session at h as its launcher's word s on it says: held,
// held with its state unknown where it could not say, or dead.
func (c *Crew) observedAs(h spec.Handle, s observe.Pane) plan.Observed {
	o := plan.Observed{Handle: h}
	switch {
	case s.Err != nil || s.Hold.Is == spec.HoldUnread:
		o.Held, o.State, o.Why = true, contract.Unknown, fmt.Sprintf("the launcher could not say whether it still runs: %v", s.Err)
	case s.Hold.Is == spec.HoldHeld:
		o.Held = true
	default:
		o.Dead, o.Exit, o.Kept = true, s.Hold.Exit, kept(c.Launcher, h.Launcher)
	}
	return o
}

// commandBound is ag on the home a command put it on, while its binding b (read
// without err) says so: its restarts stay there until a stop ends it.
func commandBound(ag plan.Agent, b Bound, err error) plan.Agent {
	if err == nil && b.CommandHome != "" {
		ag.Account, ag.AccountBy, ag.AccountBound = b.CommandHome, b.By, true
	}
	return ag
}

// observeStates puts the runtime's own state on each agent, and the session a
// resume would pick up: the binding's, or the id skein minted. An agent
// skein started that has no session record is read from its pane, as
// status reads it: one whose launcher holds nothing of it stopped,
// though the runtime's list last had it at the trust dialog. listErr is the
// launcher's, listing what it holds.
func (c *Crew) observeStates(ctx context.Context, w *plan.World, h Host, listErr error) {
	l := h.Listing(ctx, w.Observed, listErr)
	c.listed = l
	w.NoList = strings.Join(l.NoList, "; ")
	c.Reads = l.Reads
	if listErr == nil {
		c.heldSince(ctx, w, h, l.Agents)
	}
	for _, a := range l.Agents {
		o := w.Observed[a.Name]
		o.State = contract.State(a.State)
		if o.Why == "" {
			o.Why = a.Why
		}
		c.observeSession(&o, a.Name, h, l.Reads)
		o.Adopted = a.Adopted && !o.Held && !o.Dead
		o.Several = a.Several
		o.BoundRuns, o.Gone = a.BoundRuns, a.Gone
		o.AdoptedDown = a.AdoptedDown
		o.IdleSince, o.Busy = a.IdleSince, a.Busy
		o.Job, o.JobEnded = a.Job, a.JobEnded
		o.Limited = strings.HasPrefix(a.Note, contract.LimitPrefix)
		if s, err := h.StandDown(a.Name); err == nil {
			c.StandingDown(&o, s)
		}
		w.Observed[a.Name] = o
		if !o.Held && !o.Dead && o.State.Running() {
			// A session no launcher of skein's holds still takes a seat:
			// the plan leaves it, and the cap counts it.
			c.CountOutside(w, a.Name)
		}
	}
}

// heldSince asks the launcher once more for the agents of seen that run and
// that it did not hold when it was listed, and puts on w those it holds now:
// one that came up between that list and the runtime's is in the second
// alone, and is no session of somebody else's. An adopted session is one, so
// it is not asked for. A list that fails leaves w unread: none of them is
// said to be anyone else's (R5).
func (c *Crew) heldSince(ctx context.Context, w *plan.World, h Host, seen []Seen) {
	late := map[string]bool{}
	for _, a := range seen {
		o := w.Observed[a.Name]
		if !o.Held && !o.Dead && !a.Adopted && contract.State(a.State).Running() {
			late[a.Name] = true
		}
	}
	if len(late) == 0 {
		return
	}
	held, err := c.Held(ctx)
	if err != nil {
		w.Unread = c.unlisted(err)
		return
	}
	held = slices.DeleteFunc(held, func(s spec.Handle) bool { return !late[s.Agent] })
	team := map[string]string{}
	for _, a := range c.Agents {
		team[a.Name] = a.Team
	}
	c.countHeld(ctx, w, h, held, team)
	for _, s := range held {
		if holds(w.Observed[s.Agent]) { // the first list's count of the machine has it not
			w.Fleet.Machine++
			w.Fleet.MachineBy[c.Roster.Project]++
		}
	}
}

// observeSession puts on o the session a resume of agent would pick up, and
// what is known of it.
func (c *Crew) observeSession(o *plan.Observed, agent string, h Host, reads []spec.SessionRead) {
	var tx string
	if b, err := h.Bound(agent); err == nil && b.Session != "" {
		o.Session, tx = b.Session, b.Transcript
		o.Home, o.BoundTranscript, o.Account = b.Home, b.Transcript, b.Account
		if b.Closed {
			o.Transcript = b.Transcript
		}
	} else if s, err := h.Launched(agent); err == nil {
		o.Session = s
	} else if !errors.Is(err, fs.ErrNotExist) {
		o.SessionUnread = err.Error()
	}
	if o.Session == "" {
		return
	}
	o.Conversation = c.Conversation(agent, o.Session, tx)
	o.InHome = c.InHome(agent, o.Session)
	o.BoundSize = h.Size(o.Home, o.Session)
	h.Holders(o, reads)
	for _, rd := range reads {
		if rd.Err == nil && rd.Record.SessionID == o.Session {
			o.Version, o.RemoteLink = rd.Record.Version, rd.Record.RemoteLink
		}
	}
	if b, err := h.Bound(agent); err == nil && b.PID != nil {
		o.OwnPID, o.OwnStart = *b.PID, b.PIDStart
	}
}

// kept is the word of the launcher called name, among l's (a Router's
// every launcher, or l itself), for what it keeps of a dead session: the
// handle's own launcher, which wrote it, not the one the agent would start
// on now. "" where none in use is called name.
func kept(l spec.Launcher, name string) string {
	each := []spec.Launcher{l}
	if r, ok := spec.RoleOf[spec.Router](l); ok {
		each = r.Each()
	}
	for _, one := range each {
		if one.Name() == name {
			return one.Capabilities().Kept
		}
	}
	return ""
}
