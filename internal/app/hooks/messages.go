package hooks

// Messages is a SendMessage's guards composed (#946, 7.2): the rate guard,
// then the held-message guard, then the record of the message and of the
// decision. Both guards are Open (R9): what they could not read lets the
// message go and is recorded as guard.unread. The writes of a held message,
// its inbox note and its sent line, stay facts/inbox's and facts/ledger's.

import (
	"fmt"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/talk"
)

// MessageText is how much of a sent message the spool keeps on its line;
// the rest is cut, and nothing keeps the whole text until the view needs it.
const MessageText = 2000

// ToolSend is the runtime's message tool.
const ToolSend = "SendMessage"

// Messages is the reason to deny the SendMessage in, "" to let it go. It
// records message.sent, and guard.decision for a deny, and what a guard
// could not read as guard.unread. A record that fails is dropped (R9).
func Messages(in spec.Event, d Deps) string {
	if in.Tool != ToolSend {
		return ""
	}
	ctx := d.ctx()
	s := in.Send
	record := func(kind string, data map[string]any) {
		_ = RecordKind(ctx, in, kind, data, d) //nolint:errcheck // R9: fails open
	}
	reason, digest, err := rateGuard(s.To, d)
	if err != nil {
		record(event.GuardUnread, map[string]any{keyGuard: "messages", keyWhat: err.Error()})
	}
	name, held := "messages", ""
	if digest {
		// past the limit the message goes to the inbox, and only where it
		// can't is it refused as it was
		if held, err = digestFor(in, s, d); err != nil {
			record(event.GuardUnread, map[string]any{keyGuard: "digest", keyWhat: err.Error()})
		}
		if held != "" {
			name, reason = "digest", held
		}
	} else if reason == "" {
		if held, err = heldFor(ctx, in, s, d); err != nil {
			record(event.GuardUnread, map[string]any{keyGuard: "held", keyWhat: err.Error()})
		}
		if held != "" {
			name, reason = "held", held
		}
	}
	data := map[string]any{"to": s.To, "text": redact.Shapes().String(Clip(s.Message, MessageText)), "notify_when_idle": s.NotifyWhenIdle, "sent": reason == ""}
	if held != "" {
		data["held"] = true
	}
	if s.Summary != "" {
		data["local_summary"] = Clip(s.Summary, HeadLen)
	}
	record(event.MessageSent, data)
	if reason != "" {
		record(event.GuardDecision, map[string]any{keyGuard: name, keyDecision: decideDeny, keyReason: reason, keyTool: in.Tool})
	}
	return reason
}

// rateGuard counts this message to to, and is the reason to refuse it, ""
// to let it go, and whether it is past the limit and under the ceiling, for
// the caller to hold in the inbox. The rule is guard.Rate's; the count that
// cannot be read comes back as the error, for the caller to record as
// guard.unread (R9). The count is to the ceiling, so a message held past the
// limit is counted too, and a sender in a loop meets the ceiling.
func rateGuard(to string, d Deps) (string, bool, error) {
	if to == "" {
		return "", false, nil
	}
	e := roster.Effective{}
	if d.Load != nil {
		if p, err := d.Load(d.Env.Project); err == nil {
			if r, err := p.Tree.Resolve(d.Env.Agent); err == nil {
				e = r
			}
		}
	}
	in := guard.RateInput{To: to, Limit: e.MessageLimit(), Ceiling: e.MessageStop(), Window: e.MessageSpan()}
	err := errNoSends
	if d.Sends != nil {
		in.Count, err = d.Sends.CountSend(d.ctx(), spec.SendCount{
			Project: d.Env.Project, Agent: d.Env.Agent, To: to, At: d.now(), Window: in.Window, Limit: in.Ceiling,
		})
	}
	in.CountErr = err
	if dec := guard.Rate(in); dec.Deny {
		return dec.Reason, dec.Digest, err
	}
	return "", false, err
}

// digestFor holds s, a message past the limit, in its receiver's inbox with
// the others held there, and is the deny that says so; "" when the receiver
// is no roster agent's or the note could not be posted, and the message is
// refused as it was.
func digestFor(in spec.Event, s spec.Send, d Deps) (string, error) {
	if d.Load == nil || d.Bound == nil || s.To == "" {
		return "", nil
	}
	p, err := d.Load(d.Env.Project)
	if err != nil {
		return "", err
	}
	agent, err := receiver(p.Tree.Formation, s.To, d)
	if agent == "" || err != nil {
		return "", err
	}
	// the operator's focus on the receiver holds this note too
	var with talk.State
	w, ok := p.Tree.Formation.TalkWindow()
	if ok {
		if with = talk.Read(d.Dirs, d.Env.Project, agent, d.now(), w); !with.With || with.Unread != "" {
			with = talk.State{}
		}
	}
	id, kept, err := holdNote(d.ctx(), in, s, d, agent, hold{how: pastTheLimit, with: with, window: w})
	if err != nil {
		return "", err
	}
	why := "held for " + agent + ": you are past message_max to it in the window, so this joins the notes waiting in its inbox, which skein delivers together as one at its next delivery. Nothing is lost; still, batch what comes next into one message at your next checkpoint. It is " +
		id + ": " + names.Expand(names.Tool+" {send} "+agent+" --withdraw "+id+" --apply") + " takes it back while it is held"
	if kept != "" {
		why += fmt.Sprintf(". The message is over a note's %d bytes: it was kept whole in %s, and the agent is sent a pointer to it", inbox.MaxText, kept)
	}
	return why, nil
}

// pastTheLimit is the ledger's words for a SendMessage held past message_max.
const pastTheLimit = "held from SendMessage past message_max, with the others in the inbox"
