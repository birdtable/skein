package plan

// Remote Control after a switch of account. The switch drops the link each
// session was started with, and nothing else brings it back. Two steps mend
// it, each on an agent idle at its prompt:
//
// The line is typed (Relink), which links the session at once and needs no
// person's leave. Since Claude Code 2.1.347 the line takes no name, so the
// link comes back under the session's own name, without the project.
//
// The agent is parked and resumed (a Park with Relinks set), which is the
// one way to its full name, since only a start gives a link one, and the way
// where the line could not link it. It resumes the conversation under the new
// account, which shares its history there, so it is done only where a person
// allowed that ([accounts] approve_moves, or account_dialog = "resume"), and
// only where the resume would pass the guards now: an agent is never closed
// for its link's name and then left down.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// MaxRelinks is how many times a run is typed the line for one account with
// no link seen after it: past it a person links it, or a restart does.
const MaxRelinks = 3

// RelinkHold is the For of a park made to link an agent again under its full
// name. An agent held for it is no parked one that waits for a note: the
// next round resumes it.
const RelinkHold = "to link it to Remote Control again under its full name; the next round resumes it"

// atAccountDialog is why a session at the runtime's dialog on another
// account's session is not linked: what is typed there is lost.
const atAccountDialog = "it waits at Claude Code's dialog on a session of another account, which a person answers"

// approveKeys is what a person sets to let the resume go ahead.
const approveKeys = `[accounts] approve_moves = true in machine.toml, or account_dialog = "resume" in the roster, allows it`

// relink is act, a leave of a running agent, turned into the next step that
// links it to Remote Control again, where it runs with it, is idle at its
// prompt, and its home's account has moved since the run was linked: the
// account a start would pick now is read, and differs from the one it was
// linked on. So is a run the ledger shows relinked, or tried, whose record
// holds no link: that a line was typed is not that a link stands. One linked
// by its start and never tried is left, since a person may have turned it
// off. An account unread on either side relinks nothing (R5), and a
// session that is busy or waiting on a dialog is left until it is at its
// prompt, since what is typed into a dialog answers it. What it cannot do is
// said on the leave.
func relink(w World, a Agent, o Observed, act Action, now time.Time) Action {
	ran := cmp.Or(o.RanOn, o.Account)
	linked := cmp.Or(o.Relinked, ran)
	if act.Do != Leave || !a.Effective.RemoteControl || !o.HeldIdle() || w.Pick == nil || w.NoRelink || a.Relinking || a.Stopped != "" {
		return act
	}
	at, err := w.Pick(a.Pin())
	if unread := accountUnread(linked, at, err); unread != "" {
		// Said only where the record was read and holds no link (R5).
		if o.Version != "" && o.RemoteLink == "" {
			act.Reason += "; not on Remote Control, and not linked again: " + unread
		}
		return act
	}
	moved := fmt.Sprintf("its home's account moved from %s to %s, which drops Remote Control", linked, at.Label)
	gone := o.Version != "" && o.RemoteLink == "" && (o.Relinked != "" || o.Unlinks > 0)
	if linked == at.Label {
		moved = "its session has no Remote Control link since its home's account moved"
	}
	var why string
	switch {
	case linked == at.Label && !gone && (o.Relinked == "" || spec.RemoteNamed(o.Version)):
		return act // linked by its start, or by a line that took its name
	case linked == at.Label && !gone, o.UnlinkedOn == at.Label && o.RemoteLink != "":
		why = shortName(w.Project, a.Name, at.Label) // the second linked by a person since skein's tries
	case o.UnlinkedOn != at.Label || o.Unlinks < MaxRelinks:
		act.Do, act.Acct = Relink, at
		act.Reason = fmt.Sprintf("running, idle; %s: types %s", moved, spec.RemoteControlCommand(w.Project, a.Name, o.Version))
		return act
	default:
		why = noLink(at.Label, o.UnlinkWhy)
	}
	return named(w, a, o, act, unnamed{at: at, why: why, now: now})
}

// accountUnread is which side of a switch was not read, "" for neither:
// linked is the account its run was linked on, at and err the pick's now.
func accountUnread(linked string, at spec.Account, err error) string {
	switch {
	case linked == "":
		return "the account its run is on is unread"
	case err != nil:
		return "the account a start would use now is unread: " + err.Error()
	case at.Label == "":
		return "the account a start would use now is unread"
	}
	return ""
}

// shortName and noLink are what plan and status say of an agent a move to
// the account at left with its session's own name, or with no link, for why.
func shortName(project, agent, at string) string {
	return fmt.Sprintf("on Remote Control as %q, not %q, since its account moved to %s", agent, spec.RemoteName(project, agent), at)
}

func noLink(at, why string) string {
	return fmt.Sprintf("not on Remote Control since its account moved to %s (%s)", at, why)
}

// LinkNote is what status says of a running agent's Remote Control link after
// a switch of account, "" for nothing: r is what the log says of its run, and
// version and link the runtime's own record, both "" where none was read. A
// link the record holds after skein's tries is one a person made.
func LinkNote(project, agent string, r Runs, version, link string) string {
	switch {
	case r.Unlinks > 0 && link == "" && r.Unlinks < MaxRelinks:
		return noLink(r.UnlinkedOn, r.UnlinkWhy) + "; skein tries again while it is idle"
	case r.Unlinks > 0 && link == "" && r.UnlinkWhy == atAccountDialog:
		return noLink(r.UnlinkedOn, r.UnlinkWhy) + ": answer it in its session, then type " + spec.RemoteControlCommand(project, agent, version) + " there"
	case r.Unlinks > 0 && link == "":
		return noLink(r.UnlinkedOn, r.UnlinkWhy) + ": type " + spec.RemoteControlCommand(project, agent, version) + " in its session"
	case r.Unlinks > 0:
		return shortName(project, agent, r.UnlinkedOn) + "; a restart gives it its full name"
	case r.Relinked != "" && version != "" && link == "":
		return "not on Remote Control: the link made after its account moved to " + r.Relinked + " is gone; skein links it again while it is idle"
	case r.Relinked != "" && !spec.RemoteNamed(version):
		return shortName(project, agent, r.Relinked) + "; a restart gives it its full name"
	}
	return ""
}

// unnamed is why an agent has no link or the short name since its home's
// account moved to at, as read at now.
type unnamed struct {
	at  spec.Account
	why string
	now time.Time
}

// named is act, a leave of an agent whose link is lost or has the short
// name, which u says, turned into the park that gives it its full name, or
// left with what keeps it from one.
func named(w World, a Agent, o Observed, act Action, u unnamed) Action {
	due := o.IdleSince.Add(ParkFloor)
	switch keeps := unresumable(w, a, o); {
	case keeps != "":
		act.Reason += "; " + u.why + "; " + keeps
	case a.WithYou != "":
		act.Reason += "; " + u.why + "; " + a.WithYou + ": its restart waits"
	case o.IdleSince.IsZero():
		act.Reason += "; " + u.why + "; since when it is idle is unread, so it is not restarted"
	case u.now.Before(due):
		act.Reason += "; " + u.why + "; restarted once it has been idle " + ParkFloor.String()
		act.nameDue = due
	default:
		act.Do, act.Acct, act.Relinks = Park, u.at, true
		act.Reason = "idle, " + u.why + ": pauses it, and the next round resumes its conversation under its full name"
	}
	return act
}

// unresumable is why a park of a now would not come back as its own
// conversation with no person asked, "" where it would.
func unresumable(w World, a Agent, o Observed) string {
	if a.Instance || a.Adopted {
		return "only a new start gives it its full name"
	}
	if !w.Rounds {
		return "a round of the Engine restarts it for its full name"
	}
	a.Relinking = true
	do, how := how(w, a, o)
	switch _, moved, _ := switched(w, a, o); {
	case do == Resume && dialogAhead(w, a, Action{Do: Resume}) == "":
		return ""
	case moved:
		return "a restart gives it its full name and shares its conversation with that account: " + approveKeys
	}
	return "a restart for its full name would not resume its conversation (" + strings.TrimPrefix(how, "fresh: ") + ")"
}

// relinksFit takes back each park for a link's name whose resume would not
// go ahead now: a start waits on room, which would take the seat it frees,
// or a guard would hold it.
func relinksFit(ctx context.Context, p *Plan, w World, byName map[string]Agent, guards *contract.Registry, pick func(string) picked) {
	waits := ""
	for _, act := range p.Actions {
		if act.Do == Queued && waits == "" {
			waits = act.Agent
		}
	}
	for i, act := range p.Actions {
		if act.Do != Park || !act.Relinks {
			continue
		}
		held := ""
		if waits != "" {
			held = waits + " waits to start, and would take its room"
		} else {
			a := byName[act.Agent]
			fleet := without(w.Fleet, w.Project, a)
			if first, _ := contract.Check(ctx, guards, startOf(w, a, Action{Do: Resume}, &fleet, pick(a.Name))); first != nil {
				held = "its restart would be held: " + first.Reason
			}
		}
		if held != "" {
			p.Actions[i].Do, p.Actions[i].Relinks = Leave, false
			p.Actions[i].Reason = "running, " + strings.TrimSuffix(act.Reason, ": pauses it, and the next round resumes its conversation under its full name") + "; " + held
		}
	}
}

// without is f with a's own seat let go, as its park lets it go.
func without(f contract.Fleet, project string, a Agent) contract.Fleet {
	f = cloneFleet(f)
	less := func(m map[string]int, k string) {
		if m[k] > 0 {
			m[k]--
		}
	}
	f.Running, f.Machine = max(0, f.Running-1), max(0, f.Machine-1)
	less(f.ByTeam, a.Team)
	less(f.ByKind, a.Kind)
	less(f.MachineBy, project)
	return f
}

// The relink's watch of a pane: how many times it reads it, the pause
// between two reads, how many reads an Enter is given to close its dialog
// before it is pressed again, and how many times it is pressed.
const (
	linkReads   = 20
	linkWait    = 500 * time.Millisecond
	linkSettle  = 6
	linkPresses = 3
)

// relinks does each Relink of acts side by side, since each waits on its
// own pane, and logs them in the plan's order: relinked, with the account
// it is linked on, where a link was seen, else unlinked, with why. A run
// unlinked is tried again by the next rounds, MaxRelinks times.
func (d Deps) relinks(ctx context.Context, project string, acts []Action, obs map[string]Observed) []Result {
	whys := make([]string, len(acts))
	var wg sync.WaitGroup
	for i, act := range acts {
		wg.Go(func() {
			if err := step.Guard(ctx, func() error {
				whys[i] = d.link(ctx, project, act.Agent, obs[act.Agent])
				return nil
			})(); err != nil {
				whys[i] = err.Error()
			}
		})
	}
	wg.Wait()
	var out []Result
	for i, act := range acts {
		r := Result{Agent: act.Agent, Did: "linked to Remote Control again"}
		l := spec.LedgerLine{Project: project, Agent: act.Agent, Action: spec.LedgerRelinked, Reason: act.Reason, Account: act.Acct.Label}
		if whys[i] != "" {
			r.Did, r.Err = "", "relink: "+whys[i]
			l.Action, l.Reason = spec.LedgerUnlinked, whys[i]
		}
		d.write(ctx, l)
		out = append(out, r)
	}
	return out
}

// link links agent's session, o, to Remote Control again and is why it is
// not linked, "" once a link is seen. It reads the pane before it types and
// before each Enter, types nothing into a dialog, and presses Enter only on
// "Enable Remote Control" and on the linked panel's Continue. A launcher
// that shows no pane is typed into, and the runtime's record alone says
// whether it linked.
func (d Deps) link(ctx context.Context, project, agent string, o Observed) string {
	l := linking{d: d, agent: agent, o: o}
	l.before = l.id(ctx)
	now, err := l.seen(ctx)
	if err != nil {
		return "its pane could not be read, so nothing was typed: " + err.Error()
	}
	if now == spec.RemoteNothing {
		switch err := d.Launcher.Send(ctx, o.Handle, spec.RemoteControlCommand(project, agent, o.Version)); {
		case errors.Is(err, spec.ErrNotSupported):
			return "its launcher cannot type into a session"
		case err != nil:
			return "the line could not be typed: " + err.Error()
		}
	}
	for l.read = range linkReads {
		if now, err = l.seen(ctx); err != nil {
			return "its pane could not be read after the line was typed: " + err.Error()
		}
		if done, why := l.answer(ctx, now); done {
			return why
		}
		if ctx.Err() != nil {
			return "the round ended before a link was seen"
		}
		if d.Pause != nil {
			d.Pause(ctx, linkWait)
		}
	}
	if now != spec.RemoteNothing {
		return "its Remote Control dialog stays open after Enter, which a person answers"
	}
	return "no link was seen after the line was typed"
}

// linking is one session's relink as it is watched: the link it had before
// the line was typed, whether the linked panel showed, how many times Enter
// was pressed, the read before which it is not pressed again, and the read
// it is at.
type linking struct {
	d              Deps
	agent          string
	o              Observed
	before         string
	panel          bool
	pressed, again int
	read           int
}

// seen is what the session's pane shows, nothing where its launcher shows
// no pane.
func (l *linking) seen(ctx context.Context) (spec.RemoteScreen, error) {
	sc, ok := spec.ScreenOf(l.d.Launcher)
	if !ok {
		return spec.RemoteNothing, nil
	}
	text, err := sc.Screen(ctx, l.o.Handle)
	if errors.Is(err, spec.ErrNotSupported) {
		return spec.RemoteNothing, nil
	}
	return spec.RemoteScreenOf(text), err
}

// id is the session's link as the runtime's record holds it now.
func (l *linking) id(ctx context.Context) string {
	if l.d.Link == nil {
		return ""
	}
	return l.d.Link(ctx, l.agent, l.o)
}

// answer does what now, the pane's screen, asks for, and is whether the
// relink is over and why it failed, "" for a link seen.
func (l *linking) answer(ctx context.Context, now spec.RemoteScreen) (over bool, why string) {
	switch now {
	case spec.RemoteAccount:
		return true, atAccountDialog
	case spec.RemoteElsewhere:
		return true, "its Remote Control dialog is open with the cursor on another choice, which a person answers"
	case spec.RemoteNothing:
		// the panel opens only on a session already linked, whose id stands
		id := l.id(ctx)
		return l.panel || id != "" && id != l.before, ""
	case spec.RemoteEnable, spec.RemotePanel:
	}
	l.panel = l.panel || now == spec.RemotePanel
	if l.read < l.again || l.pressed == linkPresses {
		return false, ""
	}
	if err := spec.PressEnter(ctx, l.d.Launcher, l.o.Handle); err != nil {
		return true, "Enter could not be pressed in its Remote Control dialog: " + err.Error()
	}
	l.pressed, l.again = l.pressed+1, l.read+linkSettle
	return false, ""
}
