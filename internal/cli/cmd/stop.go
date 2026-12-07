package cmd

// stop, one agent stood down (R3): the request written,
// the session left to save its work, then the worktree read, and the
// session closed through its launcher only when it is settled, clean and
// pushed. A refusal says what is unsaved and leaves the agent running.
// Nothing is typed, and nothing is killed.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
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
		return ending.As(ending.Usage, ui.Die("stop needs an agent's name, --all or --team <team>"))
	case o.All || o.Team != "":
		return StopFleet(o)
	}
	fl, code := startFleet(o.File)
	if fl == nil {
		return code
	}
	ctx := context.Background()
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
	if code := mayAct(fl, names.Stop, a.Name); code != 0 {
		return code
	}
	if code := fl.talkRefuses(ledger.WithYouStop, a.Name); code != 0 {
		return code
	}
	held := !a.Instance
	if held {
		if code := holdStopped(ctx, fl, []string{a.Name}, names.Stop); code != 0 {
			return code
		}
	}
	return stopAgent(ctx, fl, *a, o, held)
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
		dryStop(ctx, s)
		return ui.End(ui.NeedsYou("dry run, nothing asked", stopLine(a.Name)))
	}
	if code := askStop(fl, &s); code != 0 {
		say(false)
		return code
	}
	wait := waitOr(o.Wait)
	asked := fleetNow()
	deadline, unheard := asked.Add(wait), asked.Add(min(deliverWait, wait))
	for {
		if why, ok := settled(fl, a.Name, s.r); ok {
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
	out := closeStopped(ctx, fl, s)
	if out.closed {
		clearAccountBy(fl.Dirs, fl.Roster.Project, a.Name)
	}
	say(out.closed)
	switch {
	case out.closed && out.stood:
		return ui.End(ui.Done(a.Name + " stood down clean, pushed, and is closed"))
	case out.closed:
		return ui.End(ui.Done(a.Name + " is closed: " + endedWords))
	case out.code == ending.Code(ending.Refused):
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s is left running: %s (R3)", a.Name, out.why))))
	}
	return out.code
}

// A stopping is one agent's stand-down under way: where its work is, the
// session asked, and once asked, the request.
type stopping struct {
	name, dir, session string
	// pid is the process the session runs in, 0 where none was read.
	pid int
	r   standdown.Request
	// h is the launcher's handle for the session when the stop began: a
	// session that ends while the stop waits is no longer listed, and the
	// close still needs the handle (B-604).
	h spec.Handle
	// made is whether the folder is a throwaway's, which skein made for it.
	made bool
}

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
			return stopping{}, stopFailed, ui.Die("could not close %s's pane: %v", a.Name, err)
		}
		logStopExit(fl, a.Name, ledger.Closed, "closed: its process had exited", obs.Exit)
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
	s := stopping{name: a.Name, dir: workDir(fl, a), h: obs.Handle, made: a.Instance}
	s.session, s.pid = askedSession(fl, a.Name, s.dir, recordedSession(fl, a.Name, obs))
	if s.session == "" {
		return s, stopFailed, ending.As(ending.Failed, ui.Die("%s runs, and no session id is known for it: no record, no binding, no minted id. Nothing can be asked of it", a.Name))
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

// dryStop says what a stand-down of s would ask, and what its worktree
// holds now. It asks nothing.
func dryStop(ctx context.Context, s stopping) {
	con.Change("ask %s to stand down  session %s", s.name, s.session)
	if why, _ := lifecycle.Unsaved(ctx, s.dir, s.made, gitRead); why != "" {
		con.Info("%s", con.Attn("its worktree now: "+why+"; the close is refused unless it saves that first"))
	} else {
		con.Info("%s", con.Note("its worktree now: clean and pushed"))
	}
}

// askStop writes s's request (D7, 1) and logs it.
func askStop(fl *crew, s *stopping) int {
	r, err := standdown.Ask(fl.Dirs, fl.Roster.Project, s.name, s.session, caller(), fleetNow())
	if err != nil {
		return ui.Die("could not write the stand-down request: %v", err)
	}
	s.r = r
	con.Change("ask %s to stand down  session %s", s.name, s.session)
	logStop(fl, s.name, ledger.Requested, "asked by "+r.By)
	return 0
}

// A stopOutcome is how a settled stand-down ended: closed, or not, with
// why and the exit it stands for.
type stopOutcome struct {
	closed bool
	// stood is whether a closed session stood down: the one reading that
	// decides both whether its launcher retires what it made and the words
	// the stop prints and records for the close (B-641).
	stood bool
	why   string
	code  int
}

// endedWords is what a close says of a session that ended during the wait,
// a crash or a close by hand: it did not stand down.
const endedWords = "its session ended during the wait, before it stood down"

// said is the close's words for o: stood down clean, or that it ended first.
func (o stopOutcome) said() string {
	if o.stood {
		return "stood down clean"
	}
	return endedWords
}

// closeStopped is R3's check on a settled s and, when its tree is clean and
// pushed, the close (D7, 5 and 6). A refusal leaves it running.
func closeStopped(ctx context.Context, fl *crew, s stopping) stopOutcome {
	why, st := lifecycle.Unsaved(ctx, s.dir, s.made, gitRead)
	if why != "" {
		logStop(fl, s.name, ledger.RefusedStop, "refused stop: "+why)
		_ = standdown.Refused(fl.Dirs, fl.Roster.Project, s.name, s.r) //nolint:errcheck // unmarked, the next stop reads this request as answered (B-110)
		con.Info("%s", con.Attn("unsaved: "+why))
		return stopOutcome{why: why, code: ending.Code(ending.Refused)}
	}
	// accepted: a session resumed outside skein becomes the record's now,
	// so its next start resumes it (B-666); a refused stop moves nothing
	rebindIfMoved(fl, s.name, s.session)
	// read before the close ends the session it reads
	stood := stoodDown(fl, s.name, s.r)
	h := fl.World.Observed[s.name].Handle
	if h.Key == "" {
		h = s.h
	}
	said := stopOutcome{stood: stood}.said()
	if err := fl.Launcher.Close(ctx, h, time.Second); err != nil {
		msg := fmt.Sprintf("%s: %s, and closing it failed: %v", s.name, said, err)
		return stopOutcome{why: msg, code: ui.Die("%s", msg)}
	}
	_ = standdown.Clear(fl.Dirs, fl.Roster.Project, s.name) //nolint:errcheck // a stale request names an old session, which no hook answers
	con.Change("close %s  %s", s.name, said)
	// The ledger line already says closed: a session that ended gives its
	// words as they are, where a clean one keeps its "closed: " (B-641).
	reason := said
	if stood {
		reason = "closed: " + said
	}
	logStop(fl, s.name, ledger.Closed, reason)
	// Clean and pushed, and closed: what the launcher made for it goes too,
	// Superset's workspace (G-006), with R3's reading as its proof (G-606):
	// a session that ended, not stood down, keeps it. A failure leaves it
	// for a person, and the stop stands.
	settled := spec.Settled{Agent: s.name, Dirty: st.Dirty, Unpushed: st.Unpushed, StoodDown: stood}
	switch err := lifecycle.Retire(ctx, fl.Launcher, fl.Roster.Project, h, settled); {
	case errors.Is(err, spec.ErrKept):
		// something still holds it, said with which source (B-663): kept, not failed
		con.Info("%s", con.Attn(fmt.Sprintf("%s's workspace is left: %v", s.name, err)))
		logStop(fl, s.name, ledger.Closed, "kept its workspace: "+err.Error())
	case err != nil:
		con.Info("%s", con.Attn(fmt.Sprintf("%s's workspace is left: %v", s.name, err)))
		logStop(fl, s.name, ledger.FailedAction, "retiring its workspace: "+err.Error())
	}
	pruneStopped(ctx, fl, s.name, stood) // its old scratch, as skein prune takes it (#3475)
	return stopOutcome{closed: true, stood: stood}
}

// clearAccountBy is a completed stop's end of a command's account override:
// the binding says the roster chose the home from now on (G-624).
// A failure is said and does not undo the stop. Park and the idle sleep do
// not call it.
func clearAccountBy(d paths.Dirs, project, agent string) {
	if err := bound.ClearAccountBy(d, project, agent); err != nil {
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
	case !now.Before(unheard) && !standdown.Delivered(fl.Dirs, fl.Roster.Project, s.name, s.r):
		return min(deliverWait, wait), true
	}
	return 0, false
}

// unsettled is what a stand-down that did not settle says, after waited:
// the session and process it asked, whether the request reached it, what
// state it is in, and what its worktree holds that is not saved (B-661,
// B-666). Its request stays, for the session to read.
func unsettled(ctx context.Context, fl *crew, s stopping, waited time.Duration) string {
	st := string(askedState(fl, s.name, s.session, fl.World.Observed[s.name].State))
	switch l, n, _ := liveOf(fl.Dirs, fl.Roster, fl.Reads, s.name, "", s.session); {
	case n == 0:
		st = "not running in any process the runtime's list holds" // a state read was another session's, in the folder
	case n == 1 && st == string(contract.Unknown) && l.Status != "":
		st = l.Status // the state as the runtime wrote it, which skein's reading leaves unknown
	}
	pid := "its process is not read"
	if s.pid > 0 {
		pid = fmt.Sprintf("pid %d", s.pid)
	}
	line := fmt.Sprintf("%s has not settled in %s: session %s (%s) is %s, and the request was %s. It stays asked; if it is busy in one long call, it reads the request when that call ends, and stands down then",
		s.name, waited, short8(s.session), pid, st, deliveredWord(fl, s.name, s.r))
	if why, _ := lifecycle.Unsaved(ctx, s.dir, s.made, gitRead); why != "" {
		line += "; its worktree holds what is not saved: " + why
	}
	return line
}

func stopLine(name string) string {
	return applyLine(names.Expand(names.Tool + " {stop} " + name + " --apply"))
}

func logStop(fl *crew, agent, action, reason string) { logStopExit(fl, agent, action, reason, nil) }

// logStopExit is logStop for a close of a pane whose process had ended: the
// status it ended with is what tells a finished agent from a crash (B-497).
func logStopExit(fl *crew, agent, action, reason string, exit *int) {
	_ = hooks.LastLinks(hooks.LinkDeps{Dirs: fl.Dirs, LastText: lastText}, //nolint:errcheck // the command's own output says it
		ledger.Line{At: fleetNow(), Project: fl.Roster.Project, Agent: agent, Action: action, Reason: reason, By: caller(), Exit: exit})
}

// lastText is the last text of the transcript at path, "" where it can't
// be read.
func lastText(path string) string {
	if tf, why := readTranscript(path); why == "" && tf != nil {
		return tf.LastText
	}
	return ""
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

// settled is whether the session has done what it was asked: idle with the
// request delivered, or no longer running at all.
func settled(fl *crew, name string, r standdown.Request) (string, bool) {
	switch {
	case !fl.World.Observed[name].Held:
		return name + "'s session has ended", true
	case stoodDown(fl, name, r):
		return name + " was told, and is idle at its prompt", true
	}
	return "", false
}

// stoodDown is whether name's session stood down as asked: it runs, read
// idle at its prompt, with the request delivered. A session that ended,
// crashed or closed by hand during the wait did not, and what its
// launcher made is kept (G-606).
func stoodDown(fl *crew, name string, r standdown.Request) bool {
	o := fl.World.Observed[name]
	return o.Held && standdown.Delivered(fl.Dirs, fl.Roster.Project, name, r) && askedState(fl, name, r.Session, o.State) == contract.Idle
}

// askedState is the state of session, the one name's stand-down asked: its
// own reading where it runs (a session resumed outside skein, which status
// reads beside the recorded one until the record moves, B-666), else what
// status read for name.
func askedState(fl *crew, name, session string, read contract.State) contract.State {
	if l, n, _ := liveOf(fl.Dirs, fl.Roster, fl.Reads, name, "", session); n == 1 && l.Session == session {
		return l.State
	}
	return read
}

func deliveredWord(fl *crew, name string, r standdown.Request) string {
	if standdown.Delivered(fl.Dirs, fl.Roster.Project, name, r) {
		return "delivered"
	}
	return "not delivered: no hook of that session has read it (it loads no skein hook, its wake did not fire, or another session runs: C-1, B-661)"
}

// outsideWhy is the refusal of a stand-down skein cannot close: the
// session runs, and no launcher of skein's holds it.
func outsideWhy(fl *crew, name string) string {
	return fmt.Sprintf("%s runs outside %s's launcher (%s): %s closes only what its launcher holds. End it where it was started, its terminal, Superset or claude stop", name, names.Tool, fl.World.Observed[name].State, names.Tool)
}
