package hooks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The runtime's event names (hooks): hookask's, which the small hook
// program reads too.
const (
	EvSessionStart        = hookask.EvSessionStart
	EvUserPromptSubmit    = hookask.EvUserPromptSubmit
	EvUserPromptExpansion = hookask.EvUserPromptExpansion
	EvPreToolUse          = hookask.EvPreToolUse
	EvPostToolUse         = hookask.EvPostToolUse
	EvPostToolUseFailure  = hookask.EvPostToolUseFailure
	EvPermissionRequest   = hookask.EvPermissionRequest
	EvNotification        = hookask.EvNotification
	EvStop                = hookask.EvStop
	EvStopFailure         = hookask.EvStopFailure
	EvSubagentStart       = hookask.EvSubagentStart
	EvSubagentStop        = hookask.EvSubagentStop
	EvPreCompact          = hookask.EvPreCompact
	EvPostCompact         = hookask.EvPostCompact
	EvPreModelSwitch      = hookask.EvPreModelSwitch
	EvPostModelSwitch     = hookask.EvPostModelSwitch
	EvElicitation         = hookask.EvElicitation
	EvElicitationResult   = hookask.EvElicitationResult
	EvFileChanged         = hookask.EvFileChanged
	EvSessionEnd          = hookask.EvSessionEnd
)

const keyTool = "tool"

// Record appends the spool line for ev, whose Kind is the native event's
// name: the spool's kind and data for it, filled from the env and the payload.
// It is the first thing every event does, and a failed write is returned
// for the caller to drop: a hook that only records fails open.
//
// Its line carries the event's step, which a prompt mints and a stop
// closes (step.go).
func Record(_ context.Context, ev spec.Event, d Deps) error {
	if d.Record == nil || !d.Env.Skein() {
		return nil
	}
	kind, data, t := kindOf(ev.Kind), dataOf(ev.Kind, ev), TurnOf(ev.Kind)
	ev.Kind = "" // the line's native is the runtime's own word, which the payload leaves unsaid
	return d.Record(d.Dirs, line(ev, kind, data, d.stampsOf(ev.Session, t), d))
}

// RecordKind appends one line of a kind of the caller's choosing, for the
// guards and the entries that record more than the event itself. The line
// carries the step open when it is written, and opens or closes none.
func RecordKind(_ context.Context, ev spec.Event, kind string, data map[string]any, d Deps) error {
	if d.Record == nil || !d.Env.Skein() {
		return nil
	}
	return d.Record(d.Dirs, line(ev, kind, data, d.stampsOf(ev.Session, During), d))
}

// line is the spool line of ev, filled from the env and the payload.
func line(ev spec.Event, kind string, data map[string]any, s stamps, d Deps) event.Event {
	e := event.Event{TS: now(d), Project: d.Env.Project, Agent: d.Env.Agent, StartID: d.Env.StartID, InstanceOf: d.Env.InstanceOf,
		Runtime: &event.Runtime{Name: d.Runtime}, Session: ev.Session, Cwd: ev.Cwd, Kind: kind, Src: "hook", Native: ev.Kind, Data: data, Step: s.step, RunID: s.run, ConfigVer: s.config}
	if d.Env.PID > 0 {
		e.Proc = &event.Proc{PID: d.Env.PID}
	}
	return e
}

func now(d Deps) time.Time {
	if d.Now == nil {
		return time.Now()
	}
	return d.Now()
}

// kindOf is the spool's kind for a native event.
func kindOf(native string) string {
	switch native {
	case EvSessionEnd:
		return event.SessionEnd
	case EvUserPromptSubmit, EvUserPromptExpansion:
		return event.TurnStart
	case EvPostToolUse:
		return event.ToolAfter
	case EvPostToolUseFailure:
		return event.ToolFailed
	case EvPermissionRequest, EvNotification, EvElicitation:
		return event.Attention
	case EvStop:
		return event.TurnEnd
	case EvStopFailure:
		return event.TurnError
	case EvSubagentStart:
		return event.SubagentStart
	case EvSubagentStop:
		return event.SubagentEnd
	case EvPreCompact:
		return event.CompactBefore
	case EvPostCompact:
		return event.CompactAfter
	case EvPreModelSwitch, EvPostModelSwitch:
		return event.ModelSwitch
	}
	return event.Native
}

// wrapper is a cross-session message's envelope (cross-session-messaging):
// the sender's name is in band.
var wrapper = regexp.MustCompile(`^\s*<cross-session-message[^>]*\bfrom="([^"]{1,200})"`)

// From is the sender a prompt's wrapper names, "" for a prompt a person
// typed.
func From(prompt string) string {
	if m := wrapper.FindStringSubmatch(prompt); m != nil {
		return m[1]
	}
	return ""
}

// HeadLen is how much of a prompt the spool keeps, redacted.
const HeadLen = 120

// whyLen is how much of a failed turn's error type its why keeps: a word
// such as rate_limit or server_error.
const whyLen = 40

// dataOf is the spool's data for a native event.
func dataOf(native string, in spec.Event) map[string]any {
	d := map[string]any{}
	switch native {
	case EvUserPromptSubmit, EvUserPromptExpansion:
		sum := sha256.Sum256([]byte(in.Prompt))
		d["prompt_sha"], d["len"] = hex.EncodeToString(sum[:8]), len(in.Prompt)
		// a typed focus is kept as talk reads it, /focus 1h as /skein:focus 1h
		d["head"] = redact.Shapes().String(Clip(in.Typed, HeadLen))
		if f := From(in.Prompt); f != "" {
			d["from"] = f
		}
	case EvPostToolUse, EvPostToolUseFailure:
		d[keyTool], d["use_id"] = in.Tool, in.ToolUse
		toolAfter(d, native, in)
		if in.Error != "" {
			d["error"] = Clip(in.Error, HeadLen)
		}
	case EvPermissionRequest:
		d["why"], d[keyTool] = "permission", in.Tool
		if in.Command == "" && in.Target != "" {
			d[KeyCall] = CallOf(in) // what the dialog asks, for the lead told of it
		}
	case EvElicitation:
		d["why"] = "elicitation"
	case EvNotification:
		d["why"], d["type"] = Why(in.Notification), in.Notification
	case EvStop:
		if n := in.Background; n >= 0 {
			d["background_tasks"] = n
		}
		stopUsage(d, in.Transcript)
		stopRefusal(d, in.Transcript)
	case EvStopFailure:
		// the error's type is the turn's why: rate_limit is a limit, any
		// other a failed turn (contract.HookSays)
		d["error"], d["why"] = Clip(in.Error, HeadLen), Clip(in.Error, whyLen)
		if in.OtherAccount {
			d["why"] = contract.TurnAccount
		}
	case EvSubagentStart, EvSubagentStop:
		d["id"], d["type"] = in.Agent, in.AgentType
	case EvPreCompact, EvPostCompact:
		d["trigger"] = in.Trigger
	case EvSessionEnd:
		d["reason"] = in.Reason
	}
	return d
}

// Why is the spool's attention reason for a Notification's type (hooks,
// Notification): a permission, a question, an elicitation, idle, or the
// type itself for the rest.
func Why(t string) string {
	switch t {
	case "permission_prompt":
		return "permission"
	case "agent_needs_input":
		return "question"
	case "elicitation_dialog", "elicitation_url_dialog":
		return "elicitation"
	case "idle_prompt":
		return "idle"
	}
	return t
}

// Clip is s on one line, cut to n bytes at a rune edge with an ellipsis.
func Clip(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n] + "…"
}
