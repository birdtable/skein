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
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/outchain"
	"github.com/birdtable/skein/internal/app/owners"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/talk"
)

// ReleaseOptions are release's argument.
type ReleaseOptions struct {
	File, Name string
}

// SendOptions are send's arguments. BodyFile is a long note's file, "-"
// for stdin, in place of Text. Ticket is the ticket the note is about
// (default: the first one its text names), Withdraw the id of a held note
// to take back and List asks which notes of the sender's are held.
type SendOptions struct {
	File, Name, Text, BodyFile, Ticket, Withdraw string
	List                                         bool
}

// Release delivers the notes held for one agent: through its hook when it
// runs, as its first prompt when it is started or resumed for them.
func Release(o ReleaseOptions) int {
	fl, code := startFleet(o.File)
	if fl == nil {
		return code
	}
	if code := declared(fl, o.Name); code != 0 {
		return code
	}
	return wake(fl, o.Name, 0)
}

// Send posts a note to one agent's inbox, from whoever runs it, and wakes
// the agent for it as release does.
func Send(o SendOptions) int {
	d, code := ReadFolders()
	if code != 0 {
		return code
	}
	if o.Withdraw != "" || o.List {
		return withdraw(d, o)
	}
	text := strings.TrimSpace(o.Text)
	if o.BodyFile != "" {
		if text, code = readBody(o.BodyFile); code != 0 {
			return code
		}
	}
	if text == "" {
		return ending.As(ending.Usage, ui.Die("the note is empty: %s", names.Expand(names.Tool+" {send} "+o.Name+" \"<text>\"")))
	}
	long := o.BodyFile != "" && inbox.Long(text)
	if inbox.Long(text) && !long {
		// The limit stays, and the way past it is in the refusal (#158).
		return ending.As(ending.Usage, ui.Die("the note is %d characters, and one note holds %d: a note is a pointer, not a report. "+
			"Put the text in a file and send that, which keeps it and sends a pointer to it: %s. Or put it in a ticket and send the pointer: %s",
			utf8.RuneCountInString(text), inbox.MaxText,
			names.Expand(names.Tool+" {send} "+o.Name+" --body-file <file> --apply"),
			names.Expand(names.Tool+" {send} "+o.Name+" \"see <the ticket>\" --apply")))
	}
	fl, code := openFleet(d, o.File)
	if fl != nil {
		fl, code = woken(context.Background(), fl) //nolint:forbidigo // the command has no context of its own; a wake plans, and the plan reads the ledger, which the Engine keeps
	}
	if fl == nil {
		return code
	}
	if code := wakeable(fl, o.Name); code != 0 {
		return code
	}
	from := caller()
	ticket, bad := noteTicket(o.Ticket, text)
	n := inbox.Note{ID: "send-" + hex4() + hex4(), At: fleetNow().UTC(), From: from, Text: text, Ticket: ticket}
	if bad {
		return ending.As(ending.Usage, ui.Die("%q is not a ticket: give its url, https://github.com/<owner>/<repo>/issues/<number>, or owner/repo#<number>", o.Ticket))
	}
	with, win := fl.holdFor(o.Name, from)
	if with.With {
		n.Hold = win.String()
	}
	if long {
		path, err := inbox.BodyPath(fl.Dirs, fl.Roster.Project, o.Name, inbox.BodyID(text))
		if err != nil {
			return ending.As(ending.Failed, ui.Die("could not tell where to keep the note for %s: %v", o.Name, err))
		}
		n.Text = inbox.Pointer(text, path)
		if con.DryRun() {
			con.Info("would keep the note's %d characters in %s", utf8.RuneCountInString(text), path)
		} else if _, err := inbox.KeepBody(fl.Dirs, fl.Roster.Project, o.Name, inbox.BodyID(text), text); err != nil {
			return ending.As(ending.Failed, ui.Die("could not keep the note for %s, so nothing was posted: %v", o.Name, err))
		}
	}
	if con.DryRun() {
		con.Info("would post to %s's inbox, from %s: %s", o.Name, from, n.Text)
		wouldReplace(fl.Dirs, fl.Roster.Project, o.Name, from, n.Ticket)
		if with.With {
			con.Info("%s", heldWords(o.Name, with))
			return 0
		}
		return wake(fl, o.Name, 1)
	}
	if n.Ticket != "" {
		if code := replaceHeld(fl.Dirs, fl.Roster.Project, o.Name, &n); code != 0 {
			return code
		}
	}
	if err := inbox.Post(fl.Dirs, fl.Roster.Project, o.Name, n); err != nil {
		return ending.As(ending.Failed, ui.Die("could not post to %s's inbox: %v", o.Name, err))
	}
	outchain.Posted(context.Background(), fl.Dirs.State, fl.Roster, o.Name, n.Spec(), ui.Warn) //nolint:forbidigo // the command has no context of its own, as Start's ctx on main
	con.Info("posted to %s's inbox as %s; %s %s --withdraw %s takes it back while it is held", o.Name, n.ID, names.Tool+" "+names.Send, o.Name, n.ID)
	if with.With {
		_ = ledger.Append(fl.Dirs, ledger.WithYouLine(fleetNow(), fl.Roster.Project, o.Name, ledger.HeldNote+" "+n.ID, with.Reason(), from)) //nolint:errcheck // the note is posted either way
		con.Info("%s", heldWords(o.Name, with))
		return 0
	}
	return wake(fl, o.Name, 0)
}

// noteTicket is the ticket a note is about: the one --ticket names, else the
// first in its text. bad says --ticket named none.
func noteTicket(flag, text string) (ticket string, bad bool) {
	if flag == "" {
		return ledger.TicketOf(text), false
	}
	t, ok := ledger.TicketRef(flag)
	return t, !ok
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

// replaceHeld records the ticket's state on n, so a later move of it drops
// the note, and withdraws the notes n replaces. A ticket that cannot be read
// leaves only its closing to drop the note.
func replaceHeld(d paths.Dirs, project, agent string, n *inbox.Note) int {
	if seen, err := ticketState(context.Background(), n.Ticket); err != nil {
		con.Info("could not read %s (%v): the note is posted, and a change of that ticket will not withdraw it", n.Ticket, err)
	} else {
		n.Seen = seen
	}
	old, err := inbox.Replace(d, project, agent, *n, fleetNow())
	for _, h := range old {
		why := "replaced by " + n.ID + ", a newer note from " + n.From + " on " + n.Ticket
		_ = ledger.Append(d, ledger.DropLine(fleetNow(), project, agent, h.ID, h.From, h.Ticket, why, n.From)) //nolint:errcheck // the note is out; the ledger line is its record
		con.Info("withdrew the note %s held for %s: %s", h.ID, agent, why)
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not withdraw the notes %s's new one replaces, so nothing was posted: %v", agent, err))
	}
	return 0
}

// withdraw lists the notes the caller has held for o.Name, or takes one back.
// Only the sender, skein's notes in its name too (#3588), and the operator any.
func withdraw(d paths.Dirs, o SendOptions) int {
	fl, code := openFleet(d, o.File)
	if fl == nil {
		return code
	}
	if code := declared(fl, o.Name); code != 0 {
		return code
	}
	from := caller()
	all, _, err := inbox.Held(fl.Dirs, fl.Roster.Project, o.Name)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read %s's inbox: %v", o.Name, err))
	}
	mine := all[:0:0]
	for _, n := range all {
		if n.From == from || from == formation.Operator {
			mine = append(mine, n)
		}
	}
	if o.Withdraw == "" {
		for _, n := range mine {
			first, _, _ := strings.Cut(n.Text, "\n")
			con.Info("%s  %s  from %s  %s", n.ID, n.At.UTC().Format("Jan 2 15:04Z"), n.From, first)
		}
		return ui.End(ui.Done(fmt.Sprintf("%d note(s) held for %s that %s may withdraw", len(mine), o.Name, from)))
	}
	i := slices.IndexFunc(mine, func(n inbox.Note) bool { return n.ID == o.Withdraw })
	if i < 0 {
		if j := slices.IndexFunc(all, func(n inbox.Note) bool { return n.ID == o.Withdraw }); j >= 0 {
			return ending.As(ending.Refused, ui.Die("the note %s was sent by %s, and only its sender withdraws it", o.Withdraw, all[j].From))
		}
		return ending.As(ending.Usage, ui.Die("no note %s is held for %s: it was delivered already, withdrawn, or never posted. %s lists what is held", o.Withdraw, o.Name,
			names.Expand(names.Tool+" {send} "+o.Name+" --held")))
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou(fmt.Sprintf("would withdraw the note %s held for %s", o.Withdraw, o.Name),
			applyLine(names.Expand(names.Tool+" {send} "+o.Name+" --withdraw "+o.Withdraw+" --apply"))))
	}
	n, at, why := mine[i], fleetNow(), "withdrawn by "+from
	if err := inbox.Drop(fl.Dirs, fl.Roster.Project, o.Name, n.ID, why, at); err != nil {
		return ending.As(ending.Failed, ui.Die("could not withdraw the note %s: %v", n.ID, err))
	}
	_ = ledger.Append(fl.Dirs, ledger.DropLine(at, fl.Roster.Project, o.Name, n.ID, n.From, n.Ticket, why, from)) //nolint:errcheck // the note is out; the ledger line is its record
	return ui.End(ui.Done(fmt.Sprintf("withdrew the note %s held for %s", n.ID, o.Name)))
}

// readBody is a long note's text from path, or from stdin for "-", at
// most inbox.MaxBody.
func readBody(path string) (string, int) {
	var r io.Reader = os.Stdin
	if path != "-" {
		f, err := os.Open(path) //nolint:gosec // the file the sender named
		if err != nil {
			return "", ending.As(ending.Usage, ui.Die("could not read the note's file: %v", err))
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, inbox.MaxBody+1))
	switch {
	case err != nil:
		return "", ending.As(ending.Usage, ui.Die("could not read the note's file: %v", err))
	case len(b) > inbox.MaxBody:
		return "", ending.As(ending.Usage, ui.Die("the note's file holds more than %d bytes: a note is a brief, not a log", inbox.MaxBody))
	}
	return strings.TrimSpace(string(b)), 0
}

// declared refuses a name the roster does not declare.
func declared(fl *crew, name string) int {
	if _, ok := fl.Roster.Agent(name); ok {
		return 0
	}
	if why := owners.New(fl.Dirs).Refusal(fl.Roster, name, caller()); why != "" { // another project's agent (#3607)
		return ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	return ending.As(ending.Usage, ui.Die("%s declares no agent called %s", fl.Roster.Project, name))
}

// wake is release's work for name, with more notes taken to be held than
// the inbox holds: a dry run's send has not posted its own. What it applies
// goes to the Engine's worker as release's Command, send's wake too.
func wake(fl *crew, name string, more int) int {
	ctx := context.Background()
	if !con.DryRun() {
		// The fleet's turn, waited for no longer than [send] wait: a note
		// left in the inbox is the fleet's next round's to deliver, which
		// nudges a running agent and starts a stopped one, so nobody
		// releases it by hand (#4694).
		wait := fl.Roster.SendWait()
		release, ok := turnWithin(ctx, fl.Roster.Project, wait)
		if !ok {
			why := fmt.Sprintf("a round of %s held the fleet's turn past %s ([send] wait), so %s is not woken now: what is held for it waits in its inbox, and the fleet's next round delivers it", fl.Roster.Project, wait, name)
			told(enginecmd.Refused(name, why))
			return ending.As(ending.Busy, ui.End(ui.Refused(why)))
		}
		defer release()
	}
	through := func(keep plan.Plan, apply func() int) int {
		return handOrApply(ctx, fl, names.Release, map[string]string{argAgent: name}, keep, apply)
	}
	gone, _, _ := fl.SweepFor(name) //nolint:errcheck // the inbox is read again below, and its error said there
	held, err := inbox.Pending(fl.Dirs, fl.Roster.Project, name)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read %s's inbox: %v", name, err))
	}
	if con.DryRun() {
		held = max(0, held-gone)
	}
	held += more
	if held == 0 {
		return ui.End(ui.Done("nothing is held for " + name))
	}
	fl.read(ctx)
	only(fl, name)
	if fl.withYou(name) != "" {
		if notes, _, err := inbox.Held(fl.Dirs, fl.Roster.Project, name); err == nil && talk.Withholds(fl.Dirs, fl.Roster.Project, name, notes, fleetNow()) {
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
			return ui.End(ui.NeedsYou(name+" runs: its hook would be nudged to deliver "+notes+plan.UnreadAfter(fl.Roster, fl.World, name, fleetNow()), applyLine(names.Expand(names.Tool+" {release} "+name+" --apply"))))
		}
		return through(stepsFor(p, name), func() int { return nudge(ctx, fl, name, notes, string(o.State)) })
	case a.Do == plan.Leave:
		con.Info("%s", lifecycle.HeldLine(name, lifecycle.DownWord(slices.ContainsFunc(fl.Agents, func(x plan.Agent) bool { return x.Name == name && x.Parked })), false))
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s is not woken: %s. %s waits in its inbox", name, a.Reason, upper(notes)))))
	case heldBack(a):
		return ending.As(ending.Failed, ui.End(ui.Refused(fmt.Sprintf("%s was not woken: %s", name, a.Reason))))
	case a.Guard == guard.NameHolder && !a.Starts():
		// the note cannot be delivered: no hook runs in a session skein did not open
		return ending.As(ending.KindOf(a.Code), ui.End(ui.Refused(fmt.Sprintf("%s: %s waits in its inbox", a.Reason, upper(notes)))))
	case !a.Starts():
		con.Info("%s", a.Reason)
		con.Info("%s", lifecycle.HeldLine(name, "queued", false))
		return ending.As(ending.KindOf(a.Code), ui.End(ui.Refused(fmt.Sprintf("%s is %s: %s waits in its inbox, and %s wakes it when room frees", name, a.QueuedAt(), notes,
			names.Expand(names.Tool+" {up} --apply --watch")))))
	}
	keep := stepsFor(p, name)
	keep.Warnings = fl.homeWrites(ctx, keep)
	printPlan(keep)
	if err := pluginFor(fl, keep); err != nil {
		return ui.Die("could not write skein's plugin: %v", err)
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing started", applyLine(names.Expand(names.Tool+" {release} "+name+" --apply"))))
	}
	return through(keep, func() int { return applyPlan(ctx, fl, keep, nil) })
}

func upper(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// nudge hands name's held notes, notes in words, to the hook of the session
// that runs it, last read as state. What came of it is told to a caller
// that asked through the Engine. A hook that does not take them leaves the
// session at its prompt parked, where nobody is with it, so its next start,
// the fleet's next round's, carries them (#4694).
func nudge(ctx context.Context, fl *crew, name, notes, state string) int {
	if err := inbox.Nudge(fl.Dirs, fl.Roster.Project, name); err != nil {
		told(enginecmd.NudgeFailed(name, err.Error()))
		return ending.As(ending.Failed, ui.Die("could not nudge %s's inbox: %v", name, err))
	}
	if left := stillHeld(fl.Dirs, fl.Roster.Project, name); left > 0 {
		if w := lifecycle.UntilBind(state, "", func() (int, error) { return left, nil }); w != "" {
			told(enginecmd.Nudged(name, "it is starting: "+w))
			return ui.End(ui.Done(name + " is starting: " + w))
		}
		// the hook has not taken them: an idle session may not run it, and
		// "delivers" said so with nothing held back (#239)
		unloaded := fmt.Sprintf("%s runs, and its hook has not delivered %s: %d still held in its inbox (its hook is not loaded, its inbox is not watched, or its session is not bound yet)", name, notes, left)
		if done, ok := parkForNotes(ctx, fl, name); ok {
			done = unloaded + "; " + done
			told(enginecmd.Nudged(name, done))
			return ui.End(ui.Done(done))
		}
		why := fmt.Sprintf("%s; it is not idle at its prompt, so it is not parked: its next start delivers them%s", unloaded, plan.UnreadAfter(fl.Roster, fl.World, name, fleetNow()))
		told(enginecmd.Refused(name, why))
		return ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	done := notes + " held, handed to its hook, not yet confirmed as read by its session" + plan.UnreadAfter(fl.Roster, fl.World, name, fleetNow())
	told(enginecmd.Nudged(name, done))
	return ui.End(ui.Done(name + " runs: " + done))
}

// parkForNotes parks name, idle at its prompt with notes its hook did not
// take, so the fleet's next round resumes it with them: what was done, and
// whether it was. Never one a person is with, nor one mid turn.
func parkForNotes(ctx context.Context, fl *crew, name string) (string, bool) {
	a := plan.Named(fl.Agents, name)
	if fl.withYou(name) != "" || fl.Unparkable(a) != "" {
		return "", false
	}
	if refused, err := parkClose(ctx, fl, a); err != nil || refused != "" {
		return "", false
	}
	why := "parked at its prompt by " + caller() + " for the notes its hook did not take: its conversation and its worktree are kept, and the fleet's next round resumes it with them"
	logStop(fl, name, parkedAction, why) //nolint:contextcheck // the record is written whatever the context says
	return why, true
}
