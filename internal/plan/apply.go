package plan

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// Deps are what Apply acts through, each a seam a test fakes.
type Deps struct {
	Launcher spec.Launcher
	Runtime  spec.Runtime
	// NoTrust is skein.toml's trust_folders = false: a start writes no
	// folder's trust in its home and leaves the trust dialog to a person.
	NoTrust bool
	// ApproveMoves is machine.toml's [accounts] approve_moves: a start has
	// the runtime approve its home's account moves first. Off, it writes
	// none, whatever trust_folders says.
	ApproveMoves bool
	// Provide makes a worktree action's folder: the launcher's own
	// workspace, or a git worktree.
	Provide func(ctx context.Context, w workspace.Workspace) error
	// Clone makes a clone action's main clone.
	Clone func(ctx context.Context, c workspace.Clone) error
	// Include copies an include action's files, and says which.
	Include func(ctx context.Context, in workspace.Include) ([]string, error)
	// Arm arms an arm action's main clone with its hooks.
	Arm func(ctx context.Context, a workspace.Arm) error
	// Setup starts a repo's setup step beside the session h a start just
	// made, and returns once it is started (lifecycle.SetupBeside).
	Setup func(ctx context.Context, h spec.Handle, s workspace.Setup) error
	// Spec is the start's spec for a, its files written: the settings and
	// MCP files, the plugin, the config home (internal/cli/cmd's).
	Spec func(ctx context.Context, a Agent) (spec.StartSpec, error)
	// Record keeps the config the start runs with under Dirs' state folder,
	// with the names of the flags its command passes (config.Record).
	Record func(ctx context.Context, d paths.Dirs, e config.Effective, flags ...string) error
	Dirs   paths.Dirs
	// Launched keeps the session id minted for a, so a later resume finds
	// the conversation before the binding is written.
	Launched func(ctx context.Context, a Agent, session string) error
	Log      func(ctx context.Context, l spec.LedgerLine) error
	// Lost, when not nil, is told each line Log could not write, and why:
	// what it says was done stands, and nothing else says it.
	Lost  func(l spec.LedgerLine, err error)
	NewID func() (string, error)
	Now   func() time.Time
	// By is who asked: SKEIN_AGENT of the caller, or operator.
	By string
	// LastQueued is each agent's last logged queue reason, so a watch logs
	// a wait once and not every round.
	LastQueued map[string]string
	// Queue, when set, is told each wait as it begins and each admission
	// that ends one: the spool's queue.held and queue.admitted, which the
	// morning report reads.
	Queue func(ctx context.Context, agent, why string, admitted bool)
	// Tell, when set, posts a note to parent's inbox about agent: Apply
	// tells a parent once when an agent it waited on leaves the queue and
	// starts.
	Tell func(ctx context.Context, parent, agent, text string) error
	// Pause waits d between two reads of a pane while a relink looks for the
	// Remote Control panel its line opens. Unset, a relink reads the pane
	// once and does not wait for a panel that is not yet drawn.
	Pause func(ctx context.Context, d time.Duration)
	// Sleep is act, a Sleep action for a, as o observed it: the
	// request and the asleep hold, or the close of one that has settled,
	// each logged with act's reason. It says what it did.
	Sleep func(ctx context.Context, a Agent, act Action, o Observed) (string, error)
	// Park is act, a Park action for a, as o observed it (#125): the parked
	// hold and the close, logged with act's reason. It says what it did.
	Park func(ctx context.Context, a Agent, act Action, o Observed) (string, error)
	// Woke lets the asleep or parked hold of a go, once a started it again.
	Woke func(ctx context.Context, a Agent) error
	// Running is who runs agent name now, read through rt again as its start
	// launches, since a start can wait minutes behind the fleet's turn or its
	// parent, and its session can come back by another way meanwhile: the live processes that hold session (the id the start
	// resumes, or the agent's last) or carry its name in dir, whoever started
	// them, said as "pid 41 (started 14:05Z)". "" is none. An error is a
	// reading that failed, and the launch is refused (R4, R9). nil checks
	// nothing.
	Running func(ctx context.Context, rt spec.Runtime, name, dir, session string) (string, error)
	// Seats is the project's room read again from the launcher as a start
	// launches: the sessions it holds, counted by team and kind without a,
	// against the cap, the share and a kind's max. The plan's counts may be
	// a kept world's, which only shapes what a command says; this read
	// decides the launch (R4). A start that no longer fits is a
	// *RoomRefusal, and any other error a reading that failed, which
	// refuses the launch. nil checks nothing.
	Seats func(ctx context.Context, a Agent, act Action) error
	// Room, when set, is the machine's turn on what its fleets share, taken
	// just before a start launches and let go before the launch: it reads
	// the machine's sessions and memory again under the turn and claims the
	// start's place, or answers a *RoomRefusal where the start no longer
	// fits. done is told whether the launch was made, and lets the claim of
	// one not made go.
	Room func(ctx context.Context, a Agent, act Action) (done func(launched bool), err error)
	// Host, when set, takes each start, sleep and park as Apply comes to
	// it, and carry does it: the machine that hosts the agent says whether
	// it is already so. nil calls carry.
	Host func(ctx context.Context, a spec.HostAction, carry func(context.Context) (string, error)) (string, error)
	// Hooks, when set, tells a launched start's lead of each hook of its
	// repo that cannot run for want of a program, once. nil tells
	// nobody.
	Hooks func(ctx context.Context, s spec.HookStart) error
	// Claim, when set, claims a start of agent for the fleet, and is false
	// where a start of it is in flight already (loop.Claim): Apply makes no
	// second. nil claims nothing.
	Claim func(ctx context.Context, agent string) (release func(), ok bool)
	// Outside, when set, runs slow outside the fleet's turn its caller
	// holds, and takes the turn again before it returns: Apply makes each
	// claimed start's folder and launch there, so a round waits on no git
	// and no launcher. nil runs everything in the turn.
	Outside func(ctx context.Context, slow func(context.Context))
}

// carried is carry for act, through d.Host where one is set, as do (one of
// spec's Host verbs).
func (d Deps) carried(ctx context.Context, project, do string, act Action, carry func(context.Context) (string, error)) (string, error) {
	if d.Host == nil {
		return carry(ctx)
	}
	return d.Host(ctx, spec.HostAction{Project: project, Agent: act.Agent, Do: do, Reason: act.Reason}, carry)
}

// A runningError is a launch not made because a already runs.
type runningError struct{ agent, held string }

func (e *runningError) Error() string {
	return fmt.Sprintf("already running: %s's session is live in %s, read again as the start launched, so no second %s was launched", e.agent, e.held, e.agent)
}

// A RoomRefusal is a launch not made because a room, read again as the
// start launched, no longer fits it: the project's (Deps.Seats: the cap,
// the team's share or a kind's max) or the machine's (Deps.Room, under its
// turn: the machine cap or memory). Guard is the guard that refused.
type RoomRefusal struct{ Guard, Reason string }

func (e *RoomRefusal) Error() string { return e.Reason }

// A Result is what Apply did with one action.
type Result struct {
	Agent string `json:"agent"`
	Did   string `json:"did"`
	Err   string `json:"error,omitempty"`
}

// Apply does what p says and nothing else (R1): each start, resume,
// restart, sleep and park, in the plan's order, each logged with its reason; each queued,
// waiting or refused agent logged when its reason is new. A failed start is logged
// and the rest go on. Where d claims starts (Claim), each start's agent is
// claimed first, and one claimed already is not started again; where d also
// steps outside the fleet's turn (Outside), each claimed agent's folder,
// files and launch run there, after every other action, in the plan's order.
func Apply(ctx context.Context, p Plan, agents []Agent, obs map[string]Observed, d Deps) []Result {
	by := map[string]Agent{}
	for _, a := range agents {
		by[a.Name] = a
	}
	pr := prepared{unmade: map[string]string{}, uncloned: map[string]string{}}
	if d.Claim == nil {
		return d.each(ctx, p.Project, p.Actions, by, obs, pr)
	}
	claimed, release := d.claim(ctx, p.Actions)
	defer release()
	var out []Result
	var inTurn, launches []Action
	for _, act := range p.Actions {
		ok, mine := claimed[act.Agent]
		switch {
		case !mine || !act.Starts() && act.Do != Worktree && act.Do != Include:
			inTurn = append(inTurn, act)
		case !ok && act.Starts():
			out = append(out, Result{Agent: act.Agent, Err: LaunchInFlight})
			d.held(ctx, p.Project, Action{Do: Queued, Agent: act.Agent, Guard: spec.GuardHolder, Reason: LaunchInFlight})
		case !ok:
			// its folder is the start's in flight
		case d.Outside != nil:
			launches = append(launches, act)
		default:
			inTurn = append(inTurn, act)
		}
	}
	out = append(out, d.each(ctx, p.Project, inTurn, by, obs, pr)...)
	if len(launches) > 0 {
		d.Outside(ctx, func(ctx context.Context) {
			out = append(out, d.each(ctx, p.Project, launches, by, obs, pr)...)
		})
	}
	return out
}

// LaunchInFlight is why a start is not made: its agent's start is in
// flight already, claimed in the fleet's turn.
const LaunchInFlight = "its start is in flight already: left to that start, which launches it"

// claim claims each agent acts start, true where this Apply claimed it and
// false where a start of it is in flight already, and answers the release
// of every claim it took.
func (d Deps) claim(ctx context.Context, acts []Action) (map[string]bool, func()) {
	claimed := map[string]bool{}
	var releases []func()
	for _, act := range acts {
		if _, seen := claimed[act.Agent]; seen || !act.Starts() {
			continue
		}
		release, ok := d.Claim(ctx, act.Agent)
		claimed[act.Agent] = ok
		releases = append(releases, release)
	}
	return claimed, func() {
		for _, r := range releases {
			r()
		}
	}
}

// each does acts, in their order, for project: Apply's work, the steps
// ahead of the starts recorded in pr.
func (d Deps) each(ctx context.Context, project string, acts []Action, by map[string]Agent, obs map[string]Observed, pr prepared) []Result {
	var out []Result
	for _, act := range acts {
		switch {
		case act.Prepares():
			pr.step(ctx, d, project, act)
		case act.Do == Queued || act.Do == Wait || act.Do == Refused || act.Do == Blocked:
			d.held(ctx, project, act)
		case act.Starts() && pr.unmade[act.Agent] != "":
			out = append(out, Result{Agent: act.Agent, Err: "its folder was not made: " + pr.unmade[act.Agent]})
		case act.Do == Sleep && d.Sleep != nil:
			out = append(out, d.down(ctx, project, d.Sleep, by[act.Agent], act, obs[act.Agent]))
		case act.Do == Park && d.Park != nil:
			out = append(out, d.down(ctx, project, d.Park, by[act.Agent], act, obs[act.Agent]))
		case act.Do == Relink && d.Launcher != nil:
			out = append(out, d.relink(ctx, project, act, obs[act.Agent]))
		case act.Starts():
			out = append(out, d.started(ctx, project, by[act.Agent], act, obs))
		}
	}
	return out
}

// started is act, a start of a, done and logged as Apply does each.
func (d Deps) started(ctx context.Context, project string, a Agent, act Action, obs map[string]Observed) Result {
	ran := false // its session runs, though its start may not have finished
	did, err := d.carried(ctx, project, spec.HostStart, act, func(ctx context.Context) (string, error) {
		did, err := d.start(ctx, project, a, act, obs[a.Name])
		ran = did != ""
		return did, err
	})
	r := Result{Agent: a.Name, Did: did}
	var run *runningError
	var room *RoomRefusal
	switch {
	case errors.As(err, &room):
		// queued on the room it no longer fits, the project's or the
		// machine's, as the plan queues it: its queued line runs the
		// fleet's next round
		r.Err = err.Error()
		d.held(ctx, project, Action{Do: Queued, Agent: a.Name, Guard: room.Guard, Reason: room.Reason})
		return r
	case errors.As(err, &run):
		// held, as the holder guard holds it: logged once while it
		// holds, and the next round reads again
		r.Err = err.Error()
		d.held(ctx, project, Action{Do: Queued, Agent: a.Name, Guard: spec.GuardHolder, Reason: err.Error()})
		return r
	case err != nil:
		r.Err = err.Error()
		d.log(ctx, project, a.Name, spec.LedgerFailed, fmt.Sprintf("%s: %v", act.Do, err))
	}
	if ran {
		d.afterStart(ctx, project, a, act)
	}
	if last, waited := d.LastQueued[a.Name]; waited && !strings.HasPrefix(last, refusedMark) && ran {
		d.admitted(ctx, project, a, did, last, act.Reason)
	}
	if d.LastQueued != nil {
		delete(d.LastQueued, a.Name)
	}
	return r
}

// provide is a worktree action: the folder made and logged with the plan's
// words, or its failure logged.
func (d Deps) provide(ctx context.Context, project string, act Action) error {
	w := act.Workspace
	err := errors.New("the plan names no folder")
	switch {
	case w == nil:
	case d.Provide == nil:
		err = fmt.Errorf("%s is not there, and nothing here makes one", w.Dir)
	default:
		err = d.Provide(ctx, *w)
	}
	if err != nil {
		d.log(ctx, project, act.Agent, spec.LedgerFailed, act.Do+": "+err.Error())
		return err
	}
	d.log(ctx, project, act.Agent, spec.LedgerWorktree, act.Reason)
	return nil
}

// prepared is what the steps ahead of the starts did not make: unmade,
// each agent whose folder or files were not made, whose start does not
// run; uncloned, each main clone not made, from which no worktree is added.
type prepared struct{ unmade, uncloned map[string]string }

// step runs one clone, worktree or include action, unless what it needs
// was not made.
func (pr prepared) step(ctx context.Context, d Deps, project string, act Action) {
	var err error
	switch {
	case act.Do == Clone:
		if err := d.clone(ctx, project, act); err != nil && act.Clone != nil {
			pr.uncloned[act.Clone.Dir] = err.Error()
		}
		return
	case act.Do == Arm:
		// fails open (R9): the start goes ahead, its clone unarmed, and the
		// failure is logged and said by doctor
		if act.Arm != nil && pr.uncloned[act.Arm.Main] == "" {
			d.arm(ctx, project, act)
		}
		return
	case pr.unmade[act.Agent] != "":
		return
	case act.Do == Worktree && act.Workspace != nil && pr.uncloned[act.Workspace.Main] != "":
		err = errors.New(act.Workspace.Repo + " was not cloned: " + pr.uncloned[act.Workspace.Main])
	case act.Do == Worktree:
		err = d.provide(ctx, project, act)
	case act.Do == Include:
		err = d.include(ctx, project, act)
	}
	if err != nil {
		pr.unmade[act.Agent] = err.Error()
	}
}

// clone is a clone action: the main clone made and logged with the plan's
// words, or its failure logged.
func (d Deps) clone(ctx context.Context, project string, act Action) error {
	err := errors.New("the plan names no clone")
	switch {
	case act.Clone == nil:
	case d.Clone == nil:
		err = fmt.Errorf("%s is not there, and nothing here clones it", act.Clone.Dir)
	default:
		err = d.Clone(ctx, *act.Clone)
	}
	if err != nil {
		d.log(ctx, project, act.Agent, spec.LedgerFailed, act.Do+": "+err.Error())
		return err
	}
	d.log(ctx, project, act.Agent, spec.LedgerCloned, act.Reason)
	return nil
}

// arm is an arm action: the clone armed and logged with the plan's words,
// or its failure logged, which is all a failure does (R9).
func (d Deps) arm(ctx context.Context, project string, act Action) {
	err := errors.New("nothing here arms a clone's hooks")
	if d.Arm != nil {
		err = d.Arm(ctx, *act.Arm)
	}
	if err != nil {
		d.log(ctx, project, act.Agent, spec.LedgerFailed, act.Do+": "+err.Error())
		return
	}
	d.log(ctx, project, act.Agent, spec.LedgerArmed, act.Reason)
}

// include is an include action: the files copied and logged by name, or
// its failure logged. One that copies nothing, every file there by now,
// logs nothing.
func (d Deps) include(ctx context.Context, project string, act Action) error {
	err := errors.New("the plan names no files")
	var copied []string
	switch {
	case act.Include == nil:
	case d.Include == nil:
		err = errors.New("nothing here copies a folder's ignored files")
	default:
		copied, err = d.Include(ctx, *act.Include)
	}
	if err != nil {
		d.log(ctx, project, act.Agent, spec.LedgerFailed, act.Do+": "+err.Error())
		return err
	}
	if len(copied) > 0 {
		d.log(ctx, project, act.Agent, spec.LedgerIncluded, strings.Join(copied, ", ")+" into "+act.Include.Dir)
	}
	return nil
}

// relink types the line that links act's session to Remote Control again
// through its launcher, and logs it with the account it links on, so the
// next round reads the run linked there and types nothing more. A launcher
// that cannot type logs the same line naming the loss instead, once, and the
// agent's next start links it; any other failure is logged, and the next
// round tries again.
func (d Deps) relink(ctx context.Context, project string, act Action, o Observed) Result {
	line := spec.RemoteControlCommand(project, act.Agent)
	r, why := Result{Agent: act.Agent, Did: "typed " + line}, act.Reason
	typed := false
	switch err := d.Launcher.Send(ctx, o.Handle, line); {
	case err == nil:
		typed = true
	case errors.Is(err, spec.ErrNotSupported):
		r.Did = "Remote Control lost: its launcher cannot type into a session"
		why = fmt.Sprintf("Remote Control lost: its home's account moved to %s, and its launcher cannot type %s into it; its next start links it again", act.Acct.Label, line)
	case err != nil:
		r.Did, r.Err = "", "relink: "+err.Error()
		d.log(ctx, project, act.Agent, spec.LedgerFailed, r.Err)
		return r
	}
	if typed {
		if open := d.closePanel(ctx, o.Handle); open != "" {
			why += "; " + open
			r.Err = "relink: " + open
			d.log(ctx, project, act.Agent, spec.LedgerFailed, r.Err)
		}
	}
	d.write(ctx, spec.LedgerLine{Project: project, Agent: act.Agent, Action: spec.LedgerRelinked, Reason: why, Account: act.Acct.Label})
	return r
}

// panelReads is how many times closePanel reads a pane for the panel, and
// panelWait the pause between two reads.
const (
	panelReads = 8
	panelWait  = 250 * time.Millisecond
)

// closePanel closes the Remote Control panel the line just typed opened, if
// the launcher can read the pane: it presses Enter, which takes the panel's
// default, Continue, and reads the pane again until the panel is gone. It
// presses nothing else, so never Disconnect. It says what is left to a
// person, "" when the panel is closed or never showed, or the launcher
// cannot read a pane.
func (d Deps) closePanel(ctx context.Context, h spec.Handle) string {
	sc, ok := spec.ScreenOf(d.Launcher)
	if !ok {
		return ""
	}
	pressed := false
	for range panelReads {
		screen, err := sc.Screen(ctx, h)
		switch {
		case err != nil && errors.Is(err, spec.ErrNotSupported):
			return ""
		case err != nil:
			return "its pane could not be read for the Remote Control panel: " + err.Error()
		case spec.RemotePanelOpen(screen):
			if !pressed {
				if err := sc.PressEnter(ctx, h); err != nil {
					return "Enter could not be pressed in the Remote Control panel: " + err.Error()
				}
				pressed = true
			}
		case pressed || d.Pause == nil:
			return ""
		}
		if d.Pause != nil {
			d.Pause(ctx, panelWait)
		}
	}
	if pressed {
		return "the Remote Control panel is still open after Enter; a person selects Continue"
	}
	return ""
}

// down is a Sleep or a Park of a by do, its failure logged.
func (d Deps) down(ctx context.Context, project string, do func(context.Context, Agent, Action, Observed) (string, error), a Agent, act Action, o Observed) Result {
	verb := spec.HostSleep
	if act.Do == Park {
		verb = spec.HostPark
	}
	did, err := d.carried(ctx, project, verb, act, func(ctx context.Context) (string, error) { return do(ctx, a, act, o) })
	r := Result{Agent: a.Name, Did: did}
	if err != nil {
		r.Err = err.Error()
		d.log(ctx, project, a.Name, spec.LedgerFailed, act.Do+": "+err.Error())
	}
	return r
}

// admitted is a queued agent's start: the spool is told, and its parent,
// who may be waiting on it with work it sent, since a lead does not poll.
// A note that can't be posted is logged and changes nothing else
// (R9).
func (d Deps) admitted(ctx context.Context, project string, a Agent, did, waited, why string) {
	if d.Queue != nil {
		d.Queue(ctx, a.Name, why, true)
	}
	if d.Tell == nil || a.Parent == "" {
		return
	}
	text := fmt.Sprintf("%s has %s: it waited in the queue (%s). Work you sent it is in its hands now.", a.Name, did, waited)
	if err := d.Tell(ctx, a.Parent, a.Name, text); err != nil {
		d.log(ctx, project, a.Name, spec.LedgerFailed, fmt.Sprintf("telling %s it %s: %v", a.Parent, did, err))
	}
}

// InboxTell is Deps.Tell through the build's inbox (spec.Inbox): the note
// goes to the parent's inbox from the agent, at now, so the surface posts
// none itself, in d's state folder. Its id carries the text's hash, so two
// notes of one start in the same millisecond (its queue and its dialog) are
// two notes, as an inbox keeps the first of an id alone.
func InboxTell(d paths.Dirs, project string, now func() time.Time) func(ctx context.Context, parent, agent, text string) error {
	return func(ctx context.Context, parent, agent, text string) error {
		in, err := spec.WiredInbox()
		if err != nil {
			return err
		}
		if d.State == "" {
			return errNoState
		}
		at := now().UTC()
		h := fnv.New32a()
		_, _ = h.Write([]byte(text)) // a hash's Write never fails
		id := fmt.Sprintf("started-%s-%s-%08x", agent, at.Format("20060102T150405.000"), h.Sum32())
		return in.Post(ctx, d.State, project, parent, spec.InboxNote{ID: id, At: at, From: agent, Text: text})
	}
}

// errNoState is a Dirs with no state folder: the home and XDG_STATE_HOME
// were not read.
var errNoState = errors.New("skein's state folder is not known")

// refusedMark marks a refusal's reason in LastQueued, as the ledger's
// LastQueued marks it.
const refusedMark = spec.LedgerRefusalMark

// held logs a queued, waiting or refused agent when its reason is new.
func (d Deps) held(ctx context.Context, project string, act Action) {
	action, last := spec.LedgerQueued, act.Reason
	// A refusal is kept with the queue's reasons, marked, so a watch logs
	// it once and a later start is no admission from a queue.
	switch act.Do {
	case Refused:
		action, last = spec.LedgerRefused, refusedMark+act.Reason
	case Blocked:
		action, last = spec.LedgerBlocked, refusedMark+act.Reason
	}
	if d.LastQueued[act.Agent] == last {
		return
	}
	if was, held := d.LastQueued[act.Agent]; (!held || strings.HasPrefix(was, refusedMark)) && action == spec.LedgerQueued && d.Queue != nil {
		d.Queue(ctx, act.Agent, act.Reason, false)
	}
	d.write(ctx, spec.LedgerLine{Project: project, Agent: act.Agent, Action: action, Reason: act.Reason, Fresh: act.Fresh && action == spec.LedgerQueued, Account: queuedAccount(act, action)})
	if d.LastQueued != nil {
		d.LastQueued[act.Agent] = last
	}
}

// LedgerLog is a Deps.Log that appends each line to the ledger the build
// wired under skein's folders d, read once where the command started.
func LedgerLog(d paths.Dirs) func(context.Context, spec.LedgerLine) error {
	return func(ctx context.Context, l spec.LedgerLine) error {
		b, err := spec.WiredLedgerBook(d.State)
		if err != nil {
			return err
		}
		return b.WriteLine(ctx, l)
	}
}

func (d Deps) log(ctx context.Context, project, agent, action, reason string) {
	d.write(ctx, spec.LedgerLine{Project: project, Agent: agent, Action: action, Reason: reason})
}

// write logs l, at now and by d.By.
func (d Deps) write(ctx context.Context, l spec.LedgerLine) {
	if d.Log == nil {
		return
	}
	l.At, l.By = d.now(), d.By
	if err := d.Log(ctx, l); err != nil && d.Lost != nil {
		d.Lost(l, err)
	}
}

func (d Deps) now() time.Time {
	if d.Now == nil {
		return time.Now()
	}
	return d.Now()
}

// start is one start, resume or restart: what it did, "" where no session of
// it runs, and why it failed. Both are said of a session its launcher left
// running though its start did not finish.
func (d Deps) start(ctx context.Context, project string, a Agent, act Action, o Observed) (string, error) {
	resume := act.Do == Resume || act.Then == Resume
	if resume && o.Session != "" && o.Conversation == spec.No {
		// claude would exit 1 at once, and every round would try it
		// again. Refused before a dead pane is closed.
		return "", fmt.Errorf("no conversation to resume: %s has no transcript", o.Session)
	}
	e := a.Effective
	if a.Instance {
		e.Agent = a.Name
	}
	sp, err := d.Spec(ctx, a)
	if err != nil {
		return "", err
	}
	sp.Config = e.Hash
	if sp.StartID == "" {
		if sp.StartID, err = d.NewID(); err != nil {
			return "", err
		}
	}
	var c spec.Command
	did := spec.LedgerStarted
	if resume {
		if o.Session == "" {
			return "", errors.New("no conversation to resume: no binding and no minted id")
		}
		did = spec.LedgerResumed
		c, err = d.Runtime.Resume(spec.SessionRef{ID: o.Session, Transcript: transcriptFor(a, o, act.Acct.Home)}, sp)
	} else {
		if sp.SessionID, err = d.NewID(); err != nil {
			return "", err
		}
		c, err = d.Runtime.Start(sp)
	}
	if err != nil {
		return "", err
	}
	if d.Record != nil {
		if err := d.Record(ctx, d.Dirs, e, c.Flags...); err != nil {
			return "", fmt.Errorf("recording its config: %w", err)
		}
	}
	before, err := d.beforeStart(ctx, act, sp.Dir, sp.AddDirs, a.Effective.Mode)
	if err != nil {
		return "", err
	}
	if d.Running != nil {
		held, err := d.Running(ctx, d.Runtime, a.Name, sp.Dir, o.Session)
		switch {
		case err != nil:
			if slow, ok := errors.AsType[*spec.SlowRead](err); ok {
				d.log(ctx, project, a.Name, spec.LedgerFailed, fmt.Sprintf("its launch check's read waited %s, its bound %s", slow.Took, slow.Bound))
			}
			return "", fmt.Errorf("could not read who runs %s as it launched, so it was not launched: %w", a.Name, err)
		case held != "":
			return "", &runningError{agent: a.Name, held: held}
		}
	}
	if act.Do == Restart {
		// The pane's process has ended, and no session of the agent's runs,
		// read again just now (Running): closing it ends nothing (R3).
		if err := d.Launcher.Close(ctx, o.Handle, time.Second); err != nil {
			return "", fmt.Errorf("closing its dead pane: %w", err)
		}
	}
	if d.Seats != nil {
		if err := d.Seats(ctx, a, act); err != nil {
			if full, ok := errors.AsType[*RoomRefusal](err); ok {
				return "", full
			}
			return "", fmt.Errorf("could not read the project's room as %s launched, so it was not launched: %w", a.Name, err)
		}
	}
	launched := func(bool) {}
	if d.Room != nil {
		if launched, err = d.Room(ctx, a, act); err != nil {
			return "", err
		}
	}
	session := sp.SessionID
	if resume {
		session = o.Session
	}
	// The launch, its record and its line are one act: a round left behind
	// as it launches still says that it did, or the next round, which reads
	// no record of it, launches the agent again.
	launching, runs := false, false
	err = step.Act(ctx, func(ctx context.Context) error {
		launching = true
		h, err := d.Launcher.Start(ctx, project, a.Name, c)
		runs = err == nil || h.Key != ""
		launched(runs)
		if runs {
			if err != nil {
				err = fmt.Errorf("its session was launched and may run, and its start did not finish: %w", err)
				before += "; " + err.Error()
			}
			d.keepLaunch(context.WithoutCancel(ctx), project, a, act, launch{h: h, did: did, session: session, dir: sp.Dir, before: before})
		}
		return err
	})
	if err != nil {
		if !launching {
			launched(false) // its place in the machine's room is let go
		}
		if runs {
			return did, err
		}
		return "", err
	}
	return did, nil
}

// launch is a start that launched: its session's handle and id, what the
// ledger calls it, its folder, and what was done of it before, ready to
// follow its reason.
type launch struct {
	h                         spec.Handle
	did, session, dir, before string
}

// keepLaunch records l, a launch of a for act: the setup step beside it, the
// old terminals its launcher left open, its
// session's id, its lead told of its repo's hooks, and its line.
func (d Deps) keepLaunch(ctx context.Context, project string, a Agent, act Action, l launch) {
	before := l.before + d.setup(ctx, l.h, act.Setup)
	for _, t := range spec.LeftOpen(d.Launcher, project, a.Name) {
		before += "; left open its old " + t
	}
	if d.Launched != nil {
		if err := d.Launched(ctx, a, l.session); err != nil {
			// The session runs and is not minted again: the line names it,
			// so a person can resume it by hand.
			d.log(ctx, project, a.Name, spec.LedgerFailed, "keeping its session id "+l.session+": "+err.Error())
		}
	}
	if err := d.tellHooks(ctx, project, a, l.dir); err != nil {
		d.log(ctx, project, a.Name, spec.LedgerFailed, "telling its lead of its repo's hooks: "+err.Error())
	}
	// The line names the session and, for a run, the ticket its task
	// names: the index's work row for it (#276).
	ticket := ""
	if a.Instance {
		ticket = spec.TicketOf(a.Why)
	}
	d.write(ctx, spec.LedgerLine{Project: project, Agent: a.Name, Action: l.did, Reason: act.Reason + before, Config: a.Effective.Hash, Session: l.session, Ticket: ticket, PastLimit: act.PastLimit})
}

// setup starts the setup step a start names beside its session h, and says
// how it went, ready to follow the start's reason: a step that could not
// start is said, and the session runs on, its brief saying the step is due.
func (d Deps) setup(ctx context.Context, h spec.Handle, s *workspace.Setup) string {
	switch {
	case s == nil:
		return ""
	case d.Setup == nil:
		return "; its setup step was not started: nothing here starts one"
	}
	if err := d.Setup(ctx, h, *s); err != nil {
		return "; its setup step was not started: " + err.Error()
	}
	return "; its setup step started beside it"
}

// beforeStart does what a start needs of the runtime first: the folder's trust
// (#337) and the mode's acceptance (#572). It says what it did, ready to
// follow the start's reason, and a start it could not make safe is refused.
func (d Deps) beforeStart(ctx context.Context, act Action, dir string, addDirs []string, mode string) (string, error) {
	trusted, err := d.trust(ctx, act, dir)
	if err != nil {
		return "", err
	}
	added, err := d.trustAdded(ctx, act, addDirs)
	if err != nil {
		return "", err
	}
	accepted, notAccepted, err := d.accept(ctx, act, mode)
	if err != nil {
		return "", err
	}
	moved := d.approveMoves(ctx, act)
	var said string
	if trusted != "" {
		said += "; trusted " + trusted + " first"
	}
	for _, k := range added {
		said += "; trusted " + k + " first"
	}
	if accepted != "" {
		said += "; accepted " + accepted + " first"
	}
	if notAccepted != "" {
		said += "; " + notAccepted
	}
	return said + moved, nil
}

// approveMoves has the runtime approve, in act's home, every move between
// the accounts the home has known before a start there, where it can and
// the machine's approve_moves is on, so an account switch on the machine holds none
// of its sessions at the runtime's account dialog. It is said ready to
// follow the start's reason, and one that fails is said and never refuses a
// start: the session only waits at the dialog.
func (d Deps) approveMoves(ctx context.Context, act Action) string {
	m, ok := d.Runtime.(spec.MoveApprover)
	if !ok || act.Home == "" || !d.ApproveMoves {
		return ""
	}
	n, err := m.ApproveMoves(ctx, act.Home)
	switch {
	case err != nil:
		return "; its account moves were not approved, so a switch of account holds it at the account dialog: " + err.Error()
	case n > 0:
		return fmt.Sprintf("; approved %d account moves in %s first", n, act.Home)
	}
	return ""
}

// trust gives dir's repository its trust in act's home before a start there,
// where the runtime can (#337) and trust_folders is not off. It says which root it trusted, "" when it did
// nothing, and a start it could not make safe is refused.
func (d Deps) trust(ctx context.Context, act Action, dir string) (string, error) {
	t, ok := d.Runtime.(spec.Truster)
	if !ok || act.Home == "" || d.NoTrust {
		return "", nil
	}
	root, err := t.Trust(ctx, act.Home, dir)
	if err != nil {
		return "", fmt.Errorf("trusting its folder: %w", err)
	}
	return root, nil
}

// trustAdded gives each directory skein hands the runtime as an added one
// (the roster's add_dirs and the agent's scratch, never one an agent names)
// its trust in act's home before a start there, where the runtime can and
// trust_folders is not off, so a fresh start asks nothing about them. It says which keys it trusted.
func (d Deps) trustAdded(ctx context.Context, act Action, dirs []string) ([]string, error) {
	t, ok := d.Runtime.(spec.AddedTruster)
	if !ok || act.Home == "" || d.NoTrust {
		return nil, nil
	}
	var out []string
	for _, dir := range dirs {
		k, err := t.TrustAdded(ctx, act.Home, dir)
		if err != nil {
			return nil, fmt.Errorf("trusting its added directory %s: %w", dir, err)
		}
		if k != "" {
			out = append(out, k)
		}
	}
	return out, nil
}

// accept records the acceptance of mode's disclaimer in act's home before a
// start there, where the runtime can and the agent asks for that mode (#572).
// It says what it recorded, "" when it did nothing, and, in notAccepted, why
// a start goes ahead without it: a home or version that could not be read, or
// a runtime version whose key skein has not read, is not a reason to refuse a
// start that only waits at the dialog, but it is said on the ledger line,
// never passed over. Any other failure refuses the start, as trust does.
func (d Deps) accept(ctx context.Context, act Action, mode string) (recorded, notAccepted string, err error) {
	t, ok := d.Runtime.(spec.Accepter)
	if !ok || act.Home == "" || mode == "" {
		return "", "", nil
	}
	recorded, err = t.Accept(ctx, act.Home, mode)
	switch {
	case errors.Is(err, spec.ErrNotRecorded):
		return "", mode + " acceptance not recorded: " + err.Error(), nil
	case err != nil:
		return "", "", fmt.Errorf("recording its permission-mode acceptance: %w", err)
	}
	return recorded, "", nil
}

// afterStart lets a hold go once a start has gone through, and tells the
// agent's lead of a runtime dialog the start launched into (act.Dialog). A
// dispatch's lead is told nothing: the start's own line in the run log says
// the agent was woken for its held note, and a note that asks for nothing is
// not sent.
func (d Deps) afterStart(ctx context.Context, project string, a Agent, act Action) {
	if (a.Asleep || a.Parked) && d.Woke != nil {
		if err := d.Woke(ctx, a); err != nil {
			d.log(ctx, project, a.Name, spec.LedgerFailed, "letting its hold go: "+err.Error())
		}
	}
	d.dialogTold(ctx, project, a, act)
}

// dialogTold tells a's lead, through its inbox and never a person, that
// act's start launched into a runtime dialog: the agent, its kind and the
// dialog, as the session opens, and what account_dialog does instead. An
// agent with no lead, or a note that can't be posted, is said on the ledger
// and changes nothing else (R9).
func (d Deps) dialogTold(ctx context.Context, project string, a Agent, act Action) {
	if act.Dialog == "" {
		return
	}
	kind := a.Kind
	if kind == "" {
		kind = "unread"
	}
	text := fmt.Sprintf("%s (kind %s) was resumed into %s, and sits at it before its brief until it is answered (account_dialog = report). account_dialog = resume passes it with the runtime's own switch, and fresh starts it fresh with its brief.", a.Name, kind, act.Dialog)
	switch {
	case d.Tell == nil || a.Parent == "":
		d.log(ctx, project, a.Name, spec.LedgerFailed, "its dialog is told to no one, as it has no lead: "+text)
	default:
		if err := d.Tell(ctx, a.Parent, a.Name, text); err != nil {
			d.log(ctx, project, a.Name, spec.LedgerFailed, fmt.Sprintf("telling %s of its dialog: %v", a.Parent, err))
		}
	}
}

// queuedAccount is the account a command asked of a queue or wait line's
// start, which the line keeps for the start that runs it.
func queuedAccount(act Action, action string) string {
	if action == spec.LedgerQueued {
		return act.AccountPin
	}
	return ""
}
