package hooks

// Messages is a SendMessage's guards composed (#946, 7.2): the rate guard,
// then the held-message guard, then the record of the message and of the
// decision. Both guards are Open (R9): what they could not read lets the
// message go and is recorded as guard.unread. The writes of a held message,
// its inbox note and its sent line, stay facts/inbox's and facts/ledger's.

import (
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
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
	reason, err := rateGuard(s.To, d)
	if err != nil {
		record(event.GuardUnread, map[string]any{keyGuard: "messages", "what": err.Error()})
	}
	name, held := "messages", ""
	if reason == "" {
		if held, err = heldFor(in, s, d); err != nil {
			record(event.GuardUnread, map[string]any{keyGuard: "held", "what": err.Error()})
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
// to let it go. The rule is guard.Rate's; the count that cannot be read comes
// back as the error, for the caller to record as guard.unread (R9).
func rateGuard(to string, d Deps) (string, error) {
	if to == "" {
		return "", nil
	}
	limit := config.DefaultMessageMax
	if d.Load != nil {
		if p, err := d.Load(d.Env.Project); err == nil {
			if e, err := p.Tree.Resolve(d.Env.Agent); err == nil {
				limit = e.MessageLimit()
			}
		}
	}
	in := guard.RateInput{To: to, Limit: limit, Window: config.MessageWindow}
	err := errNoSends
	if d.Sends != nil {
		in.Count, err = d.Sends.CountSend(d.ctx(), spec.SendCount{
			Project: d.Env.Project, Agent: d.Env.Agent, To: to, At: d.now(), Window: config.MessageWindow, Limit: limit,
		})
	}
	in.CountErr = err
	if dec := guard.Rate(in); dec.Deny {
		return dec.Reason, err
	}
	return "", err
}
