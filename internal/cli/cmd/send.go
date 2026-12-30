package cmd

// Wake on message: a lead cannot SendMessage a session that is not
// running, so it sends to skein instead, or its SendMessage is held for
// skein by the hook. send posts a note to the agent's
// inbox and wakes it; release wakes it for what is held already. A woken
// agent is started or resumed inside R4's guards, queued when there is no
// room, with the notes as its first prompt, and one that runs has its hook
// nudged to deliver them. A person's stop holds an agent down whatever is
// sent to it: the note waits until a start.

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/outchain"
	"github.com/birdtable/skein/internal/app/owners"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/talk"
)

// ReleaseOptions are the argument of a delivery of the notes held.
type ReleaseOptions struct {
	File, Name string
}

// SendOptions are send's arguments. BodyFile is a long note's file, "-"
// for stdin, in place of Text. Ticket is the ticket the note is about
// (default: the first one its text names), Withdraw the id of a held note, or "all",
// to take back and Held delivers every note held for the agent, posting none:
// under --dry-run it lists them. Words, in place of Name and Text, are the
// agents and the text as typed (sendWords).
type SendOptions struct {
	File, Name, Text, BodyFile, Ticket, Withdraw, Decides, Opinion string
	Words                                                          []string
	Held                                                           bool
	read                                                           *string // BodyFile's text, read already for several agents
}

// Release delivers the notes held for one agent: through its hook when it
// runs, as its first prompt when it is started or resumed for them.
func Release(o ReleaseOptions) int { return releaseIn(rootCtx(), o) }

// releaseIn is Release for the caller, and in the environment, ctx carries.
func releaseIn(ctx context.Context, o ReleaseOptions) int {
	fl, code := startFleet(ctx, o.File)
	if fl == nil {
		return code
	}
	if code := declared(fl, o.Name); code != 0 {
		return code
	}
	return wake(ctx, fl, o.Name, 0, false)
}

// Send posts a note to one agent's inbox, from whoever runs it, and wakes
// the agent for it as release does.
func Send(o SendOptions) int {
	if len(o.Words) > 0 {
		return sendWords(rootCtx(), o)
	}
	return sendIn(rootCtx(), o)
}

// sendIn is Send for the caller, and in the environment, ctx carries.
func sendIn(ctx context.Context, o SendOptions) int {
	d, code := readFolders(ctx)
	if code != 0 {
		return code
	}
	if o.Withdraw != "" || o.Held {
		return ofHeld(ctx, d, o)
	}
	text, long, code := noteText(o)
	if code != 0 {
		return code
	}
	fl, code := sendFleet(ctx, d, o.File)
	if fl == nil {
		return code
	}
	fl.SweepOnly = o.Name // a send reads no agent's notes but its own, once (wake's SweepFor)
	if code := wakeable(ctx, fl, o.Name); code != 0 {
		return code
	}
	from := callerOf(ctx)
	ticket, bad := loop.NoteTicket(o.Ticket, text)
	n := inbox.Note{ID: "send-" + hex4() + hex4(), At: fleetNow().UTC(), From: from, Text: text, Ticket: ticket, Decides: o.Decides, Opinion: o.Opinion}
	if bad {
		return ending.As(ending.Usage, ui.Die("%q is not a ticket: give its url, https://github.com/<owner>/<repo>/issues/<number>, or owner/repo#<number>", o.Ticket))
	}
	rate := hooks.SendRate{Project: fl.Roster.Project, From: from, To: o.Name, Tree: fl.Tree, At: fleetNow(), Sends: engineKept(fl.Dirs.State), DryRun: con.DryRun()}
	end := runcost.Trace("step send rate")
	v := rate.Count(ctx)
	end()
	if v.Refused != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused(v.Refused)))
	}
	with, win := fl.holdFor(o.Name, from)
	if with.With {
		n.Hold = win.String()
	}
	if long {
		if n.Text, code = keepBody(ctx, fl, o.Name, text); code != 0 {
			return code
		}
	}
	if con.DryRun() {
		return wouldSend(ctx, fl, o.Name, n, with)
	}
	if n.Ticket != "" {
		if code := replaceHeld(ctx, fl.Dirs, fl.Roster.Project, o.Name, &n); code != 0 {
			return code
		}
	}
	if err := postHeld(ctx, fl, o.Name, n, with); err != nil {
		return ending.As(ending.Failed, ui.Die("could not post to %s's inbox: %v", o.Name, err))
	}
	outchain.Posted(ctx, fl.Dirs.State, fl.Roster, o.Name, n.Spec(), ui.Warn)
	con.Info("posted to %s's inbox as %s; %s %s --withdraw %s takes it back while it is held", o.Name, n.ID, names.Tool+" "+names.Send, o.Name, n.ID)
	if with.With {
		saysHeld(o.Name)
		return ui.End(ui.Done(notePosted + ", " + heldWords(o.Name, with)))
	}
	if v.Said != "" {
		con.Info("%s", v.Said)
	}
	if rate.KeptHeld(ctx, fl.Dirs, v, text, n.Ticket) {
		saysHeld(o.Name)
		return ui.End(ui.Done(waitsIn(o.Name)))
	}
	return fl.bringTo(ctx, o.Name)
}

// bringTo ends a send whose note to name is stored: the fleet's loop brings it
// to name, and the send wakes name itself where no round would.
func (fl *crew) bringTo(ctx context.Context, name string) int {
	if fl.looped(ctx) {
		if code, ok := leftToLoop(ctx, fl, name); ok {
			return code
		}
	}
	return posted(name, func() int { return wake(ctx, fl, name, 0, true) })
}

// ofHeld is a send that posts nothing: --withdraw takes a held note back, and
// --held delivers those that wait, or lists them in a dry run.
func ofHeld(ctx context.Context, d paths.Dirs, o SendOptions) int {
	switch {
	case !o.Held:
		return withdraw(ctx, d, o)
	case con.DryRun():
		return listHeld(ctx, d, o)
	}
	return releaseIn(ctx, ReleaseOptions{File: o.File, Name: o.Name})
}

// sendFleet is the fleet at file as a send opens it, for the caller ctx
// carries, and awake, once an Engine that restarts is back; nil where it
// could not be, and code is the exit it takes.
func sendFleet(ctx context.Context, d paths.Dirs, file string) (*crew, int) {
	if code := OutwaitsRestart(ctx, d.State); code != 0 {
		return nil, code
	}
	end := runcost.Trace("step fleet open")
	fl, code := openFleetIn(ctx, d, file)
	end()
	if fl == nil {
		return nil, code
	}
	defer runcost.Trace("step fleet woken")()
	return woken(ctx, askedBy(ctx, fl))
}

// wouldSend says, in a dry run, what posting n to name's inbox would do.
func wouldSend(ctx context.Context, fl *crew, name string, n inbox.Note, with talk.State) int {
	con.Info("would post to %s's inbox, from %s: %s", name, n.From, n.Text)
	wouldReplace(fl.Dirs, fl.Roster.Project, name, n.From, n.Ticket)
	if with.With {
		con.Info("%s", heldWords(name, with))
		return 0
	}
	return wake(ctx, fl, name, 1, false)
}

// noteText is the note o sends, its text or its file's: long where a file's is
// more than one note holds, so a pointer to it is what is sent. A note no
// agent could be sent has been refused, and code is the exit it takes.
func noteText(o SendOptions) (text string, long bool, code int) {
	text = strings.TrimSpace(o.Text)
	if o.read != nil {
		text = *o.read
	} else if o.BodyFile != "" {
		body, err := loop.NoteBody(o.BodyFile, os.Stdin, os.Open, inbox.MaxBody)
		if err != nil {
			return "", false, ending.As(ending.Usage, ui.Die("%v", err))
		}
		text = body
	}
	if text == "" {
		return "", false, ending.As(ending.Usage, ui.Die("the note is empty: %s", names.Expand(names.Tool+" {send} "+o.Name+" \"<text>\"")))
	}
	long = o.BodyFile != "" && inbox.Long(text)
	if inbox.Long(text) && !long {
		applies := ""
		if os.Getenv("SKEIN_AGENT") != "" { //nolint:forbidigo // cli.config.3: nothing hands the command its environment
			applies = " --apply" // an agent's line acts with it alone, until v0.7
		}
		// The limit stays, and the way past it is in the refusal (#158).
		return "", false, ending.As(ending.Usage, ui.Die("the note is %d bytes, and one note holds %d: a note is a pointer, not a report. "+
			"Split it, or put the text in a file the agent reads and send that, which keeps it and sends a pointer to it: %s. Or put it in a ticket and send the pointer: %s",
			len(text), inbox.MaxText,
			names.Expand(names.Tool+" {send} "+o.Name+" --body-file <file>"+applies),
			names.Expand(names.Tool+" {send} "+o.Name+" \"see <the ticket>\""+applies)))
	}
	return text, long, 0
}

// keepBody keeps text, too long for one note, in a file name reads, and is
// the pointer to it that is posted; a dry run says it would.
func keepBody(ctx context.Context, fl *crew, name, text string) (pointer string, code int) {
	path, err := inbox.BodyPath(fl.Dirs, fl.Roster.Project, name, inbox.BodyID(text))
	if err != nil {
		return "", ending.As(ending.Failed, ui.Die("could not tell where to keep the note for %s: %v", name, err))
	}
	if con.DryRun() {
		con.Info("would keep the note's %d characters in %s", utf8.RuneCountInString(text), path)
	} else if _, err := inbox.KeepBody(ctx, fl.Dirs, fl.Roster.Project, name, inbox.BodyID(text), text); err != nil {
		return "", ending.As(ending.Failed, ui.Die("could not keep the note for %s, so nothing was posted: %v", name, err))
	}
	return inbox.Pointer(text, path), 0
}

// wouldReplace says, in a dry run, which held notes from the same sender on
// the same ticket the new note would withdraw.
func wouldReplace(d paths.Dirs, project, agent, from, ticket string) {
	if ticket == "" {
		return
	}
	old, _ := inbox.HeldFrom(d, project, agent, from) //nolint:errcheck // a dry run's preview; the apply reads again
	for _, h := range old {
		if h.Ticket == ticket && !h.Quiet {
			con.Info("would withdraw the note %s it replaces, held for %s about %s", h.ID, agent, ticket)
		}
	}
}

// ticketWithin is how long a send reads its ticket before it stores the note.
const ticketWithin = 500 * time.Millisecond

// replaceHeld records the ticket's state on n, so a later move of it drops
// the note, and withdraws the notes n replaces. A ticket not read within
// ticketWithin does not hold the note back: no move of it drops the note
// then, which the send says.
func replaceHeld(ctx context.Context, d paths.Dirs, project, agent string, n *inbox.Note) int {
	asked, done := context.WithTimeout(ctx, ticketWithin)
	defer done()
	if seen, err := ticketState(asked, n.Ticket); err != nil {
		con.Info("could not read %s (%v): the note is posted, and a change of that ticket will not withdraw it", n.Ticket, err)
	} else {
		n.Seen = seen
	}
	err := step.Act(ctx, func(ctx context.Context) error { // each note out, with its line
		old, err := inbox.Replace(ctx, d, project, agent, *n, fleetNow())
		for _, h := range old {
			why := "replaced by " + n.ID + ", a newer note from " + n.From + " on " + n.Ticket
			_ = ledger.AppendDone(ctx, d, ledger.DropLine(fleetNow(), project, agent, h.ID, h.From, h.Ticket, why, n.From)) //nolint:errcheck // the note is out; the ledger line is its record
			con.Info("withdrew the note %s held for %s: %s", h.ID, agent, why)
		}
		return err
	})
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not withdraw the notes %s's new one replaces, so nothing was posted: %v", agent, err))
	}
	return 0
}

// declared refuses a name the roster does not declare.
func declared(fl *crew, name string) int {
	if _, ok := fl.Roster.Agent(name); ok {
		return 0
	}
	if why := owners.New(fl.Dirs).Refusal(fl.Roster, name, fl.By); why != "" { // another project's agent
		return ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	return ending.As(ending.Usage, ui.Die("%s declares no agent called %s", fl.Roster.Project, name))
}

// wakeTurn is the fleet's turn for a wake of name, waited for no longer
// than [send] wait, and what lets it go; a dry run takes none. A turn not
// had in time is why name is not woken now, handed back for wake to say.
func wakeTurn(ctx context.Context, fl *crew, name string) (release func(), why string) {
	if con.DryRun() {
		return func() {}, ""
	}
	wait := fl.Roster.SendWait()
	release, ok := turnWithin(ctx, fl.Roster.Project, wait)
	if !ok {
		return nil, fmt.Sprintf("a round of %s held the fleet's turn past %s ([send] wait), so %s is not woken now: what is held for it waits in its inbox, and the fleet's next round delivers it", fl.Roster.Project, wait, name)
	}
	return release, ""
}

// hold is the turn release lets go held as fl's (fl.turn), which a start
// the wake applies steps out of while it launches, and what lets it go; a
// dry run took no turn, and holds none.
func (fl *crew) hold(release func()) func() {
	if con.DryRun() {
		return release
	}
	fl.turn = holding(fl.Roster.Project, release)
	return fl.turn.let
}

// wake is release's work for name, with more notes taken to be held than
// the inbox holds: a dry run's send has not posted its own. posted is a
// send's note in the inbox, which the wake is for whether or not the rest
// can be counted (pendingRead). What it applies goes to the Engine's worker
// as release's Command, send's wake too.
func wake(ctx context.Context, fl *crew, name string, more int, posted bool) int {
	// A note left in the inbox is the fleet's next round's to deliver,
	// which nudges a running agent and starts a stopped one, so nobody
	// releases it by hand.
	release, why := wakeTurn(ctx, fl, name)
	if why != "" {
		told(ctx, enginecmd.Refused(name, why))
		leftHeld(ctx, fl.Dirs, fl.Roster.Project, name, why)
		return ending.As(ending.Busy, ui.End(ui.Refused(why)))
	}
	defer fl.hold(release)()
	through := func(keep plan.Plan, apply func() int) int {
		return handOrApply(ctx, fl, names.VerbRelease, map[string]string{argAgent: name}, keep, apply)
	}
	_, held, err := fl.SweepFor(ctx, name) // the send's one read of name's notes
	if code := pendingRead(err, name, more, posted, &held); code != 0 {
		return code
	}
	held += more
	if held == 0 {
		return ui.End(ui.Done(nothingHeld + name))
	}
	fl.readKept(ctx)
	only(fl, name)
	if fl.withYou(name) != "" {
		if notes, _, err := inbox.Held(fl.Dirs, fl.Roster.Project, name); err == nil && talk.Withholds(fl.Dirs, fl.Roster.Project, name, notes, fleetNow()) {
			saysHeld(name)
			return ui.End(ui.Done("the notes for " + name + " wait for the focus to end: " + fl.withYou(name)))
		}
	}
	for i := range fl.Agents {
		if fl.Agents[i].Name == name {
			// woken as an on-demand agent is: resumed where it has a
			// conversation, and left where a stop holds it
			fl.Agents[i].OnDemand, fl.Agents[i].Held, fl.Agents[i].HeldUnread = true, held, ""
		}
	}
	fl.World.Agents = fl.Agents
	p := plan.Make(ctx, fl.World, fl.guards(), fl.Now())
	if p.Unread != "" {
		return ending.As(ending.Failed, ui.Die("nothing can be planned: %s", p.Unread))
	}
	place(ctx, fl, &p)
	a, _ := actionFor(p, name)
	notes := lifecycle.HeldPhrase(held)
	o := fl.World.Observed[name]
	switch {
	case a.Do == plan.Leave && o.Held:
		if con.DryRun() {
			return dryRan("nothing delivered: " + name + " runs, and its hook would be nudged to deliver " + notes + plan.UnreadAfter(fl.Roster, fl.World, name, fleetNow()))
		}
		return through(stepsFor(p, name), func() int { return nudge(ctx, fl, name, notes, string(o.State)) })
	case a.Do == plan.Leave:
		con.Info("%s", lifecycle.HeldLine(name, lifecycle.DownWord(slices.ContainsFunc(fl.Agents, func(x plan.Agent) bool { return x.Name == name && x.Parked })), false))
		leftHeld(ctx, fl.Dirs, fl.Roster.Project, name, a.Reason)
		return stays(ending.Refused, ui.Refused(fmt.Sprintf("%s is not woken: %s. %s waits in its inbox", name, a.Reason, upper(notes))))
	case heldBack(a):
		leftHeld(ctx, fl.Dirs, fl.Roster.Project, name, a.Reason)
		return stays(ending.Failed, ui.Refused(fmt.Sprintf("%s was not woken: %s", name, a.Reason)))
	case a.Guard == guard.NameHolder && !a.Starts():
		// the note cannot be delivered: no hook runs in a session skein did not open
		leftHeld(ctx, fl.Dirs, fl.Roster.Project, name, a.Reason)
		return stays(ending.KindOf(a.Code), ui.Refused(fmt.Sprintf("%s: %s waits in its inbox", a.Reason, upper(notes))))
	case !a.Starts():
		con.Info("%s", a.Reason)
		con.Info("%s", lifecycle.HeldLine(name, "queued", false))
		leftHeld(ctx, fl.Dirs, fl.Roster.Project, name, a.Reason)
		return stays(ending.KindOf(a.Code), ui.Refused(fmt.Sprintf("%s is %s: %s waits in its inbox, and %s wakes it when room frees", name, a.QueuedAt(), notes,
			names.Expand(names.Tool+" {up}"))).Because(reasons.CauseQueued))
	}
	keep := stepsFor(p, name)
	keep.Warnings = fl.homeWrites(ctx, keep)
	printPlan(keep)
	if err := pluginFor(fl, keep); err != nil {
		return ui.Die("could not write skein's plugin: %v", err)
	}
	if con.DryRun() {
		return dryRan("nothing started")
	}
	return through(keep, func() int { return applyPlan(ctx, fl, keep, nil) })
}

// nothingHeld opens the ending of a wake with no note to deliver.
const nothingHeld = "nothing is held for "

// stays ends a wake that wakes nobody: as e, or a dry run on e's words.
func stays(kind string, e ui.Ending) int {
	if con.DryRun() {
		return dryRan("nothing delivered: " + e.What())
	}
	return ending.As(kind, ui.End(e))
}

func upper(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// nudge hands name's held notes, notes in words, to the hook of the session
// that runs it, last read as state. What came of it is told to a caller
// that asked through the Engine. A hook that does not take them leaves the
// session at its prompt parked, where nobody is with it, so its next start,
// the fleet's next round's, carries them.
func nudge(ctx context.Context, fl *crew, name, notes, state string) int {
	if err := inbox.Nudge(ctx, fl.Dirs, fl.Roster.Project, name); err != nil {
		told(ctx, enginecmd.NudgeFailed(name, err.Error()))
		return ending.As(ending.Failed, ui.Die("could not nudge %s's inbox: %v", name, err))
	}
	left, waited, err := stillHeld(fl.Dirs, fl.Roster.Project, name)
	if waited && err == nil && left > 0 {
		if w := lifecycle.UntilBind(state, "", func() (int, error) { return left, nil }); w != "" {
			told(ctx, enginecmd.Nudged(name, "it is starting: "+w))
			return ui.End(ui.Done(name + " is starting: " + w))
		}
		// the hook has not taken them: an idle session may not run it, and
		// "delivers" said so with nothing held back (#239)
		unloaded := fmt.Sprintf("waiting in %[1]s's inbox (not read yet): %[1]s runs, and its hook has not delivered %[2]s: %[3]d still held in its inbox (its hook is not loaded, its inbox is not watched, or its session is not bound yet)", name, notes, left)
		if done, ok := fl.ParkForNotes(ctx, name, fl.read, parkWithin); ok {
			done = unloaded + "; " + done
			told(ctx, enginecmd.Nudged(name, done))
			return ui.End(ui.Done(done))
		}
		why := fmt.Sprintf("%s; it is not idle at its prompt, so it is not paused: its next start delivers them%s", unloaded, plan.UnreadAfter(fl.Roster, fl.World, name, fleetNow()))
		told(ctx, enginecmd.Refused(name, why))
		return ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	done := lifecycle.Taken(name, notes, left, err) + plan.UnreadAfter(fl.Roster, fl.World, name, fleetNow())
	told(ctx, enginecmd.Nudged(name, done))
	return ui.End(ui.Done(name + " runs: " + done))
}

// postHeld posts n to agent to's inbox, with the line that says a focus
// holds it where with is one: one act of ctx's step.
func postHeld(ctx context.Context, fl *crew, to string, n inbox.Note, with talk.State) error {
	return step.Act(ctx, func(ctx context.Context) error {
		if err := inbox.Post(ctx, fl.Dirs, fl.Roster.Project, to, n); err != nil {
			return err
		}
		if with.With {
			_ = ledger.AppendDone(ctx, fl.Dirs, ledger.WithYouLine(fleetNow(), fl.Roster.Project, to, ledger.HeldNote+" "+n.ID, with.Reason(), n.From)) //nolint:errcheck // the note is posted either way
		}
		return nil
	})
}
