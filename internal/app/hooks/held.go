package hooks

// A message to a teammate that is down: the runtime's SendMessage
// reaches only a session that runs, and fails "not reachable" for one that
// sleeps, waits on demand, stopped or is queued, so a lead's ticket to an
// asleep builder went nowhere and the night stalled on it. A SendMessage to
// a roster agent of this project whose session does not run is denied and
// held instead: the message goes into the agent's inbox and a sent line
// into the ledger, as skein send writes them, and the watch's next round
// wakes the agent with the inbox as its first prompt. One that runs
// is left to SendMessage. A person's stop still holds its agent down: the
// note waits for a start.
//
// It fails open: what it cannot read lets the message go through, which
// says whether it reached anyone, and records guard.unread.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/talk"
)

// heldFor is the deny that holds s for its receiver, "" to let it go.
func heldFor(ctx context.Context, in spec.Event, s spec.Send, d Deps) (string, error) {
	if d.Bound == nil || d.Holds == nil || s.To == "" {
		return "", nil
	}
	hi := guard.HeldInput{Sender: d.Env.Agent}
	p, err := d.Load(d.Env.Project)
	if err != nil {
		return "", err
	}
	agent, err := receiver(p.Tree.Formation, s.To, d)
	hi.Receiver, hi.ReadErr = agent, err
	var with talk.State
	var window time.Duration
	if agent != "" && err == nil {
		hi.Runs, hi.RunsErr = running(d, agent)
		if hi.Runs && hi.RunsErr == nil {
			// A session that runs gets the message from SendMessage, unless
			// the operator has focused on it: then it waits for the focus
			// to end.
			if w, ok := p.Tree.Formation.TalkWindow(); ok {
				with = talk.Read(d.Dirs, d.Env.Project, agent, d.now(), w)
				hi.Focused = with.With && with.Unread == ""
				window = w
			}
		}
	}
	// The rule is guard.Held's; what could not be read comes back as the
	// error, for the caller to record as guard.unread (R9).
	switch dec := guard.Held(hi); {
	case dec.Held:
		return "", errors.New(dec.Reason)
	case !dec.Deny:
		return "", hi.ReadErr
	}
	if !hi.Focused {
		with = talk.State{}
	}
	holds, err := d.Holds(ctx, d.Env.Project)
	if err != nil {
		return "", err
	}
	id, kept, err := holdNote(ctx, in, s, d, agent, hold{how: heldFromSend, replace: true, with: with, window: window})
	if err != nil {
		return "", err
	}
	n := len(s.Message)
	start := names.Expand(names.Tool + " {start} " + agent + " --apply")
	why := "held for " + agent + "; skein wakes it and delivers this as its first prompt. Nothing more to do: a running " +
		names.Expand(names.Tool+" {up} --apply --watch") + " wakes it, and without one, " + names.Expand(names.Tool+" {send} "+agent+" --held --apply") + " does"
	if h, ok := holds[agent]; ok && !plan.Wakes(h.Reason) {
		why = "held for " + agent + ", which a person stopped (" + names.Tool + " " + names.FromVerb(h.By) + ", " + clock.HM(h.At) +
			"): nothing wakes it, and the message waits in its inbox until " + start + ", which its lead or the operator runs"
	}
	if with.With {
		why = "held for " + agent + ": " + with.Reason() + ", and the operator's focus is not cut by an agent's message. skein delivers this when the focus ends, and nothing is dropped"
	}
	why += ". It is " + id + ": " + names.Expand(names.Tool+" {send} "+agent+" --withdraw "+id+" --apply") + " takes it back while it is held, and it is dropped if its ticket closes or moves"
	if kept != "" {
		why += fmt.Sprintf(". The message is %d bytes, over a note's %d: it was kept whole in %s, and the agent is sent a pointer to it", n, inbox.MaxText, kept)
	}
	return why, nil
}

// receiver is the roster agent to names: its name, or the socket of a
// session the agent's binding names, whether that session runs or not:
// one that runs is then held only while the operator is focused on
// it, as a message by name is, and one that ended takes the down agent's
// path. "" is no agent of this roster: a binding whose pid now runs as
// another process, a pid used again, is not that agent's, and the next
// binding naming the pid is read; an ended pid that several bindings name
// is the newest binding's.
func receiver(f *formation.Formation, to string, d Deps) (string, error) {
	if _, ok := f.Agent(to); ok {
		return to, nil
	}
	pid, ok := socketPID(to)
	if !ok {
		return "", nil
	}
	ended, at := "", time.Time{}
	for _, a := range f.Agents {
		b, err := d.Bound(d.Dirs, d.Env.Project, a.Name)
		if err != nil || b.PID == nil || *b.PID != pid {
			continue
		}
		switch d.alive(pid, "") {
		case spec.Unread:
			return "", fmt.Errorf("could not read whether pid %d runs", pid)
		case spec.Yes:
			switch state.Runs(b, d.alive) {
			case spec.Unread:
				return "", fmt.Errorf("could not read whether pid %d is %s's session", pid, a.Name)
			case spec.No:
				continue // another agent's binding may name the pid now
			case spec.Yes:
			}
			return a.Name, nil
		case spec.No:
			// the pid ended: the newest binding naming it is read below
		}
		// an ended pid that more than one binding names was the newest one's
		if ended == "" || b.At.After(at) {
			ended, at = a.Name, b.At
		}
	}
	return ended, nil
}

// socketPID is the pid a cross-session address names: uds:<dir>/<pid>.sock.
func socketPID(to string) (int, bool) {
	path, ok := strings.CutPrefix(to, "uds:")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(path), ".sock"))
	return n, err == nil && n > 0
}

// running is whether agent's session runs, by its binding's process.
func running(d Deps, agent string) (bool, error) {
	b, err := d.Bound(d.Dirs, d.Env.Project, agent)
	if errors.Is(err, bound.ErrNone) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if b.PID == nil {
		return false, fmt.Errorf("%s's binding names no process", agent)
	}
	switch state.Runs(b, d.alive) {
	case spec.Yes:
		return true, nil
	case spec.Unread:
		return false, fmt.Errorf("could not read whether %s runs", agent)
	case spec.No:
	}
	return false, nil
}

// alive is Deps.Alive, unread where the edge filled none: a session whose
// process cannot be read is unknown, never down (R5).
func (d Deps) alive(pid int, start string) spec.Tri {
	if d.Alive == nil {
		return spec.Unread
	}
	return d.Alive(pid, start)
}

// heldFromSend is the ledger's words for a SendMessage held for an agent
// that does not run, or that the operator is focused on.
const heldFromSend = "held from SendMessage"

// A hold is how a note comes into an inbox: how, the sent line's words;
// replace, whether it stands for the held notes on its ticket; with, the
// operator's focus that holds it for window when with.With.
type hold struct {
	how     string
	replace bool
	with    talk.State
	window  time.Duration
}

// holdNote posts s into agent's inbox as a SendMessage's note, kept whole
// when long, with a sent line in the ledger saying how it came there. It is
// the note's id and where a long message was kept, "" when it fit.
func holdNote(ctx context.Context, in spec.Event, s spec.Send, d Deps, agent string, h hold) (id, kept string, err error) {
	with := h.with
	from := d.Env.Agent
	id = "msg-" + in.ToolUse
	if in.ToolUse == "" {
		id = "msg-" + strconv.FormatInt(d.now().UnixNano(), 36)
	}
	// A message over the limit is kept whole, as send keeps one, and the
	// note is the pointer to it.
	text := s.Message
	if inbox.Long(text) {
		bid := inbox.BodyID(text)
		path, err := inbox.KeepBody(ctx, d.Dirs, d.Env.Project, agent, bid, text)
		if err != nil {
			return "", "", fmt.Errorf("keeping the message for %s: %w", agent, err)
		}
		text, kept = inbox.Pointer(text, path), path
	}
	note := inbox.Note{ID: id, At: d.now().UTC(), From: from, Text: text, Ticket: ledger.TicketOf(s.Message)}
	if with.With {
		note.Hold = h.window.String()
		_ = ledger.AppendContext(ctx, d.Dirs, ledger.WithYouLine(d.now(), d.Env.Project, agent, ledger.HeldNote+" "+id, with.Reason(), from)) //nolint:errcheck // the note is posted either way
	}
	if note.Ticket != "" && d.Ticket != nil {
		// what the ticket is now, so a later move of it drops the note
		if seen, err := d.Ticket(ctx, note.Ticket); err == nil {
			note.Seen = seen
		}
	}
	if h.replace {
		// a newer message about the same ticket stands for the held ones
		replaced, err := inbox.Replace(ctx, d.Dirs, d.Env.Project, agent, note, d.now())
		for _, r := range replaced {
			_ = ledger.AppendContext(ctx, d.Dirs, ledger.DropLine(d.now(), d.Env.Project, agent, r.ID, r.From, r.Ticket, "replaced by "+id+", a newer message from "+from+" on "+note.Ticket, from)) //nolint:errcheck // the note is out; the ledger line is its record
		}
		if err != nil {
			return "", "", fmt.Errorf("withdrawing the messages %s's new one replaces: %w", agent, err)
		}
	}
	if err := inbox.Post(ctx, d.Dirs, d.Env.Project, agent, note); err != nil {
		return "", "", fmt.Errorf("posting to %s's inbox: %w", agent, err)
	}
	// The line is what a running watch reads, and what wakes it.
	n := utf8.RuneCountInString(s.Message)
	_ = ledger.AppendContext(ctx, d.Dirs, ledger.Line{At: d.now(), Project: d.Env.Project, Agent: agent, Action: ledger.Sent, //nolint:errcheck // the note is posted; a round or a release reads the inbox
		Reason: fmt.Sprintf("a message from %s, %d characters, %s", from, n, h.how), By: from, Ticket: ledger.TicketOf(s.Message)})
	return id, kept, nil
}
