package cmd

// stop, one agent stood down (R3): the request written,
// the session left to save its work, then the worktree read, and the
// session closed through its launcher only when it is settled, clean and
// pushed. A refusal says what is unsaved and leaves the agent running.
// Nothing is typed, and nothing is killed.

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/standdowns"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// StopOptions are stop's argument and flags.
type StopOptions struct {
	File, Name string
	// Names are several agents to stand down, each checked on its own
	// (G-516): in place of Name, All and Team.
	Names []string
	// Wait is how long to wait for the session to settle (D7, 5).
	Wait time.Duration
	// All stands every running agent down, and Team every running agent of
	// one team: in place of Name.
	All  bool
	Team string
}

// DefaultStopWait is how long stop waits for a session to save its work.
const DefaultStopWait = 10 * time.Minute

// deliverWait is how long a stop waits for the session to read its
// stand-down at all: a request no hook has read in that time is one the
// session does not hear, and waiting the whole of DefaultStopWait on it is
// the hang B-661 saw. The stop then ends, naming the session it asked.
var deliverWait = 2 * time.Minute

// stopPoll is how often stop and stop --all read the world again while a
// stand-down is under way; up --watch and run keep statusPoll.
var stopPoll = 250 * time.Millisecond //nolint:gochecknoglobals // a seam the tests set, as statusPoll

// gitRead is the worktree reader, a seam for the tests.
var gitRead = gitread.Read

// Stop stands o.Name down.
func Stop(o StopOptions) int {
	switch {
	case len(o.Names) > 0 && (o.Name != "" || o.All || o.Team != ""):
		return ending.As(ending.Usage, ui.Die("stop takes agent names, or --all, or --team, and not more than one of them"))
	case len(o.Names) > 0:
		return StopFleet(o)
	case o.Name != "" && (o.All || o.Team != ""):
		return ending.As(ending.Usage, ui.Die("stop takes an agent's name, or --all, or --team, and not both"))
	case o.All && o.Team != "":
		return ending.As(ending.Usage, ui.Die("stop takes --all or --team, not both"))
	case o.Name == "" && !o.All && o.Team == "":
		return because(reasons.CauseNoName, ending.As(ending.Usage, ui.Die("stop needs an agent's name, --all or --team <team>")))
	case o.All || o.Team != "":
		return StopFleet(o)
	}
	ctx := rootCtx()
	fl, code := startFleet(ctx, o.File)
	if fl == nil {
		return code
	}
	fl.by = fleetNow().Add(waitOr(o.Wait))
	fl.read(ctx)
	if fl.World.Unread != "" {
		return ending.As(ending.Failed, ui.Die("what runs could not be read: %s", fl.World.Unread))
	}
	var a *plan.Agent
	for i := range fl.Agents {
		if fl.Agents[i].Name == o.Name {
			a = &fl.Agents[i]
		}
	}
	if a == nil {
		return ending.As(ending.Usage, ui.Die("%s has no agent or running instance called %s", fl.Roster.Project, o.Name))
	}
	if code := mayAct(ctx, fl, names.Stop, a.Name); code != 0 {
		return code
	}
	if code := fl.talkRefuses(ctx, ledger.WithYouStop, a.Name); code != 0 {
		return code
	}
	if code, ended := stopHanded(ctx, fl, *a, o); ended || code != 0 {
		return code
	}
	return stopAgent(ctx, fl, *a, o, !a.Instance)
}

// stopAgent is the stand-down of a, which fl has read: stop's, and the
// Lifecycle's that remove and team ask. held is whether this stop holds a
// from the watch, which an applied stop says once its outcome is known.
func stopAgent(ctx context.Context, fl *crew, a plan.Agent, o StopOptions, held bool) int {
	say := func(down bool) {
		if held && !con.DryRun() {
			heldNote([]string{a.Name}, down, plan.NotesLeft(fl.Dirs, fl.Roster.Project, []string{a.Name}))
		}
	}
	s, step, code := beginStop(ctx, fl, a)
	switch step {
	case stopGone:
		say(true)
		ui.AddOutcome(a.Name, ui.ResultStopped, "") // a dry run's too: there is nothing to do
		return ui.End(ui.Done(a.Name + " is not running"))
	case stopOutside:
		say(false)
		return ending.As(ending.Refused, ui.End(ui.Refused(outsideWhy(fl, a.Name))))
	case stopPane:
		if con.DryRun() {
			return ui.End(ui.NeedsYou("dry run, nothing closed", stopLine(a.Name)))
		}
		say(true)
		return ui.End(ui.Done(a.Name + "'s pane is closed"))
	case stopFailed:
		say(false)
		return code
	}
	if con.DryRun() {
		dryStop(ctx, s, fl.World.Observed[a.Name].State.MidTurn())
		return ui.End(ui.NeedsYou("dry run, nothing asked", stopLine(a.Name)))
	}
	if code := askStop(ctx, fl, &s); code != 0 {
		say(false)
		return code
	}
	wait := waitOr(o.Wait)
	asked := fleetNow()
	deadline, unheard := asked.Add(wait), asked.Add(min(deliverWait, wait))
	for {
		if why, ok := fl.Settled(ctx, a.Name, s.Request); ok {
			con.Info("%s", con.Note(why))
			break
		}
		if bound, over := pastBound(fl, s, deadline, unheard, wait); over {
			say(false)
			ui.End(ui.StoppedAt(unsettled(ctx, fl, s, bound), stopLine(a.Name)+" checks again"))
			return ending.Code(ending.Refused)
		}
		<-fleetAfter(stopPoll)
		fl.read(ctx)
	}
	out := fl.CloseStopped(ctx, s)
	if out.Closed {
		clearAccountBy(ctx, fl.Dirs, fl.Roster.Project, a.Name)
	}
	say(out.Closed)
	switch {
	case out.Closed && out.Stood:
		return ui.End(ui.Done(a.Name + " stood down clean, pushed, and is closed"))
	case out.Closed:
		return ui.End(ui.Done(a.Name + " is closed: " + loop.EndedWords))
	case out.Code == ending.Code(ending.Refused):
		e := ui.Refused(fmt.Sprintf("%s is left running: %s (R3)", a.Name, out.Why))
		if out.Unsaved {
			e = e.Because(reasons.CauseUnsavedWork)
		}
		return ending.As(ending.Refused, ui.End(e))
	}
	return out.Code
}

// stopping and stopOutcome are a stand-down under way and how it ended
// (loop.Stopping, loop.StopOutcome).
type (
	stopping    = loop.Stopping
	stopOutcome = loop.StopOutcome
)

// What beginStop found.
type stopStep int

const (
	stopAsk     stopStep = iota // running: ask it
	stopGone                    // not running
	stopOutside                 // running, and no launcher of skein's holds it
	stopPane                    // its process had exited: its pane is closed, or would be
	stopFailed                  // a failure, printed, with its code
)

// beginStop is a's stand-down up to the request: an exited process's pane
// closed and logged, or the worktree and session the request names.
func beginStop(ctx context.Context, fl *crew, a plan.Agent) (stopping, stopStep, int) {
	obs := fl.World.Observed[a.Name]
	switch {
	case obs.Dead:
		// The process has ended: closing its pane ends nothing (R3).
		con.Change("close %s  its process has exited; its pane is left", a.Name)
		if con.DryRun() {
			return stopping{}, stopPane, 0
		}
		if err := fl.Launcher.Close(ctx, obs.Handle, time.Second); err != nil {
			why := fmt.Sprintf("could not close %s's pane: %v", a.Name, err)
			return stopping{Failed: why}, stopFailed, ui.Die("%s", why)
		}
		logStopExit(ctx, fl, a.Name, ledger.Closed, "closed: its process had exited", obs.Exit)
		return stopping{}, stopPane, 0
	case !obs.Held && obs.State.Running():
		// Its session is up, and no launcher of skein's holds it: started
		// by hand, in Superset or with --bg. skein closes only what its
		// launcher holds (R3), so it is refused, not called not running
		// while status calls it running (B-241).
		return stopping{}, stopOutside, 0
	case !obs.Held:
		return stopping{}, stopGone, 0
	}
	s := stopping{Name: a.Name, Dir: workDir(fl, a), Handle: obs.Handle, Made: a.Instance}
	s.Session, s.PID = askedSession(ctx, fl, a.Name, s.Dir, recordedSession(fl, a.Name, obs))
	if s.Session == "" {
		s.Failed = a.Name + " runs, and no session id is known for it: no record, no binding, no minted id. Nothing can be asked of it"
		return s, stopFailed, ending.As(ending.Failed, ui.Die("%s", s.Failed))
	}
	return s, stopAsk, 0
}

// workDir is where a's work is: its own folder, or the project's.
func workDir(fl *crew, a plan.Agent) string {
	if d, err := fl.startDir(a); err == nil {
		return d
	}
	return fl.Tree.Dir()
}

// dryStop says what a stand-down of s would ask, whether it is midTurn,
// and what its worktree holds now. It asks nothing.
func dryStop(ctx context.Context, s stopping, midTurn bool) {
	con.Change("ask %s to stand down  session %s", s.Name, s.Session)
	if midTurn {
		con.Info("%s", con.Attn("it is mid turn now: the stand-down is asked at once and it ends its turn first"))
	}
	if why, _ := lifecycle.Unsaved(ctx, s.Dir, s.Made, gitRead); why != "" {
		con.Info("%s", con.Attn("its worktree now: "+why+"; the close is refused unless it saves that first"))
	} else {
		con.Info("%s", con.Note("its worktree now: clean and pushed"))
	}
}

// askStop writes s's request (D7, 1) and logs it.
func askStop(ctx context.Context, fl *crew, s *stopping) int {
	r, err := fl.Stand.Ask(ctx, s.Name, s.Session, callerOf(ctx))
	if err != nil {
		s.Failed = fmt.Sprintf("could not write the stand-down request: %v", err)
		return ui.Die("%s", s.Failed)
	}
	s.Request = r
	con.Change("ask %s to stand down  session %s", s.Name, s.Session)
	fl.Stand.Log(ctx, s.Name, loop.Requested, "asked by "+r.By, nil)
	return 0
}

// clearAccountBy is a completed stop's end of a command's account override:
// the binding says the roster chose the home from now on (G-624).
// A failure is said and does not undo the stop. Park and the idle sleep do
// not call it.
func clearAccountBy(ctx context.Context, d paths.Dirs, project, agent string) {
	if err := bound.ClearAccountBy(ctx, d, project, agent); err != nil {
		con.Info("%s", con.Attn(fmt.Sprintf("%s's binding still says a command chose its account: %v", agent, err)))
	}
}

func waitOr(d time.Duration) time.Duration { return cmp.Or(d, DefaultStopWait) }

// pastBound is whether s's wait is over, and which bound ended it: the whole
// wait at deadline, or, at unheard, the time a session has to read its
// request at all, for one no hook has read (B-661).
func pastBound(fl *crew, s stopping, deadline, unheard time.Time, wait time.Duration) (time.Duration, bool) {
	now := fleetNow()
	switch {
	case !now.Before(deadline):
		return wait, true
	case !now.Before(unheard) && !fl.Stand.Delivered(s.Name, s.Request):
		return min(deliverWait, wait), true
	}
	return 0, false
}

// unsettled is what a stand-down that did not settle says, after waited:
// the session and process it asked, whether the request reached it, what
// state it is in, and what its worktree holds that is not saved (B-661,
// B-666). Its request stays, for the session to read.
func unsettled(ctx context.Context, fl *crew, s stopping, waited time.Duration) string {
	st := string(fl.AskedState(ctx, s.Name, s.Session, fl.World.Observed[s.Name].State))
	switch l, n, _ := liveOf(ctx, fl, s.Name, "", s.Session); {
	case n == 0:
		st = "not running in any process the runtime's list holds" // a state read was another session's, in the folder
	case n == 1 && st == string(contract.Unknown) && l.Status != "":
		st = l.Status // the state as the runtime wrote it, which skein's reading leaves unknown
	}
	pid := "its process is not read"
	if s.PID > 0 {
		pid = fmt.Sprintf("pid %d", s.PID)
	}
	line := fmt.Sprintf("%s has not settled in %s: session %s (%s) is %s, and the request was %s. It stays asked; if it is busy in one long call, it reads the request when that call ends, and stands down then",
		s.Name, waited, short8(s.Session), pid, st, deliveredWord(fl, s.Name, s.Request))
	if why, _ := lifecycle.Unsaved(ctx, s.Dir, s.Made, gitRead); why != "" {
		line += "; its worktree holds what is not saved: " + why
	}
	return line
}

func stopLine(name string) string {
	return applyLine(names.Expand(names.Tool + " {stop} " + name + " --apply"))
}

// logStopExit logs a stop; exit, for a close of a pane whose process had
// ended, is the status it ended with, which tells a finished agent from a crash (B-497).
func logStopExit(ctx context.Context, fl *crew, agent, action, reason string, exit *int) {
	_ = hooks.LastLinks(ctx, hooks.LinkDeps{Dirs: fl.Dirs, LastText: statusread.LastTextOf(ctx, EngineReads, fl.Dirs.State, fl.Roster.Project, agent)}, //nolint:errcheck // the command's own output says it
		ledger.Line{At: fleetNow(), Project: fl.Roster.Project, Agent: agent, Action: action, Reason: reason, By: fl.By, Exit: exit})
}

// recordedSession is the session skein recorded for name: the binding's,
// or the id skein minted at its start (obs.Session). Only an agent with
// neither takes the session status matched to it, which may be by its
// folder alone (B-666, #668's proof).
func recordedSession(fl *crew, name string, obs plan.Observed) string {
	return cmp.Or(obs.Session, sessionOf(fl, name, obs))
}

// sessionOf is the session a stand-down names: the live record's, then the
// binding's, then the id skein minted.
func sessionOf(fl *crew, name string, obs plan.Observed) string {
	for _, a := range fl.report.Agents {
		if a.Name == name && a.Session != "" {
			return a.Session
		}
	}
	return obs.Session
}

func deliveredWord(fl *crew, name string, r loop.Request) string {
	if fl.Stand.Delivered(name, r) {
		return "delivered"
	}
	return "not delivered: no hook of that session has read it (it loads no skein hook, its wake did not fire, or another session runs)"
}

// standing is a stop's and a park's side of the machine (loop.Stand).
type standing struct{ fl *crew }

func (m standing) Ask(ctx context.Context, agent, session, by string) (loop.Request, error) {
	r, err := standdowns.Ask(ctx, m.fl.Dirs, m.fl.Roster.Project, agent, standdowns.Request{Session: session, By: by, Asked: fleetNow()})
	return asLoop(r), err
}

func (m standing) Delivered(agent string, r loop.Request) bool {
	return standdowns.Delivered(m.fl.Dirs, m.fl.Roster.Project, agent, standdowns.Request{Nonce: r.Nonce})
}

func (m standing) Refuse(ctx context.Context, agent string, r loop.Request) {
	_ = standdowns.Refused(ctx, m.fl.Dirs, m.fl.Roster.Project, agent, standdowns.Request{Nonce: r.Nonce}) //nolint:errcheck // unmarked, the next stop reads this request as answered (B-110)
}

func (m standing) Clear(ctx context.Context, agent string) {
	_ = standdowns.Clear(ctx, m.fl.Dirs, m.fl.Roster.Project, agent) //nolint:errcheck // a stale request names an old session, which no hook answers
}

func (m standing) Live(ctx context.Context, agent, session string) (contract.State, bool) {
	l, n, _ := liveOf(ctx, m.fl, agent, "", session)
	return l.State, n == 1 && l.Session == session
}

func (m standing) Dir(a plan.Agent) string { return workDir(m.fl, a) }

func (m standing) Session(ctx context.Context, a plan.Agent, o plan.Observed, dir string) string {
	session, _ := askedSession(ctx, m.fl, a.Name, dir, recordedSession(m.fl, a.Name, o))
	return session
}

func (standing) Unsaved(ctx context.Context, dir string, made bool) (string, spec.Settled) {
	why, st := lifecycle.Unsaved(ctx, dir, made, gitRead)
	return why, spec.Settled{Dirty: st.Dirty, Unpushed: st.Unpushed}
}

func (m standing) Rebind(ctx context.Context, agent, session string) {
	rebindIfMoved(ctx, m.fl, agent, session)
}

func (m standing) Retire(ctx context.Context, h spec.Handle, s spec.Settled) error {
	return lifecycle.Retire(ctx, m.fl.Launcher, m.fl.Roster.Project, h, s)
}

func (m standing) Prune(ctx context.Context, s loop.Stopping, stood bool) {
	pruneStopped(ctx, m.fl, s, stood)
}

func (m standing) Gone(agent string) { waitGone(m.fl.report, agent) }

func (m standing) Holds() plan.Holds { return holdsOf(m.fl.Dirs, m.fl.Roster.Project) }

func (m standing) Log(ctx context.Context, agent string, e loop.Event, reason string, exit *int) {
	logStopExit(context.WithoutCancel(ctx), m.fl, agent, [...]string{ledger.Requested, ledger.Closed, ledger.RefusedStop, parkedAction, ledger.FailedAction}[e], reason, exit)
}

func (standing) Change(format string, a ...any) { con.Change(format, a...) }
func (standing) Attn(line string)               { con.Info("%s", con.Attn(line)) }
func (standing) Die(line string) int            { return ui.Die("%s", line) }
func (m standing) Outside(agent string) string  { return outsideWhy(m.fl, agent) }

func asLoop(r standdowns.Request) loop.Request {
	return loop.Request{Session: r.Session, By: r.By, Nonce: r.Nonce}
}

// outsideWhy is the refusal of a stand-down skein cannot close: the
// session runs, and no launcher of skein's holds it.
func outsideWhy(fl *crew, name string) string {
	return fmt.Sprintf("%s runs outside %s's launcher (%s): %s closes only what its launcher holds. End it where it was started, its terminal, Superset or claude stop", name, names.Tool, fl.World.Observed[name].State, names.Tool)
}
