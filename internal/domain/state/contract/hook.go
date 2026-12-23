package contract

import (
	"cmp"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SourceHook is a state the runtime's hook events gave, the first of the
// status sources, before the list's (spec.SourceList) and the records'
// (spec.SourceRecord).
const SourceHook = "hook"

// The hook events' kinds a state is read from, in the
// spool's words: the last of HookKinds sets it, and one of HookAfter after
// an attention says the wait was answered.
const (
	HookSessionStart = "session.start"
	HookSessionEnd   = "session.end"
	HookTurnStart    = "turn.start"
	HookTurnEnd      = "turn.end"
	HookTurnError    = "turn.error"
	HookAttention    = "attention"
)

// HookKinds are the kinds a session's last hook event is read from,
// HookAfter the tool events read after it, and HookTurns the kinds that
// start or end a turn, the last of which says when the session came to its
// prompt and what it left running.
var (
	HookTurns = []string{HookSessionStart, HookTurnStart, HookTurnEnd, HookTurnError}                                //nolint:gochecknoglobals // a table, read only
	HookKinds = []string{HookSessionStart, HookSessionEnd, HookTurnStart, HookTurnEnd, HookTurnError, HookAttention} //nolint:gochecknoglobals // a table, read only
	HookAfter = []string{"tool.before", "tool.after", "tool.failed"}                                                 //nolint:gochecknoglobals // a table, read only
)

// hookWaits are the notes an attention's why gives a wait, in the session
// list's own words where it has them, so NeedFor reads the same from
// either.
var hookWaits = map[string]string{"permission": string(NeedPermission), "question": string(NeedQuestion), "elicitation": "elicitation"} //nolint:gochecknoglobals // a table, read only

// Past is the state an agent's last hook event at or before a past moment
// says it was in then, and false where it says nothing: a kind or why it
// does not know. A session that ended there is exited: nothing at that
// moment says whether it ran again.
func Past(h *HookReading) (Derived, bool) {
	if h == nil {
		return Derived{}, false
	}
	if h.Kind == HookSessionEnd {
		return Derived{State: Exited, Source: SourceHook}, true
	}
	return HookSays(h, spec.Unread)
}

// HookSays is the state a session's last hook event h says, hasTurn
// whether the session has had a turn, and false where it says nothing. A tool
// event after a session start says a turn is on.
func HookSays(h *HookReading, hasTurn spec.Tri) (Derived, bool) {
	var d Derived
	switch h.Kind {
	case HookSessionStart, HookTurnEnd, HookTurnError:
		d.State = Idle
		switch {
		case h.Kind == HookSessionStart && h.ToolAfter:
			d.State = Working
		case h.Kind == HookTurnEnd && h.backgroundWorks():
			d.State, d.Note = Working, BackgroundNote(h.Background)
		case hasTurn == spec.No:
			d.State = Starting
		case h.Kind == HookTurnError:
			d.State, d.Note = failed(h.Detail)
		}
	case HookTurnStart:
		d.State = Working
	case HookAttention:
		switch note, wait := hookWaits[h.Detail]; {
		case h.ToolAfter:
			// a tool ran after it, so whatever it waited on was answered and
			// the turn goes on, a why skein does not know too (an account's
			// dialog): the list's wait from before it says nothing now
			d.State = Working
		case h.Detail == "idle" && h.backgroundWorks():
			// the nudge comes while background tasks run too
			d.State, d.Note = Working, BackgroundNote(h.Background)
		case h.Detail == "idle":
			// the runtime's own nudge that the session sat at its prompt,
			// which changes nothing of how its last turn ended
			d.State = Idle
			if h.Turn == HookTurnError {
				d.State, d.Note = failed(h.TurnWhy)
			}
		case !wait:
			return Derived{}, false
		default:
			d.State, d.Note = WaitingOnYou, note
			if note == string(NeedPermission) {
				d.Asks = h.Call
			}
		}
	default:
		return Derived{}, false
	}
	d.Source = SourceHook
	return d, true
}

// failed is the state and note of a session whose last turn failed for why.
func failed(why string) (State, string) {
	switch why {
	case TurnLimit:
		// limited until the account's reset, which its reading says (LimitAs)
		return Idle, LimitNote
	case TurnAccount:
		return WaitingOnYou, AccountNote
	}
	return Idle, ""
}

// A HookReading is the last hook event a session's runtime sent: which
// session, its kind and detail, when, and whether a tool's end followed it
// (the index's names). Tool is when the session's last tool event came, zero
// for none; a reading with only that has no Kind.
type HookReading struct {
	Session, Kind, Detail string
	// Call is what a permission prompt asks for, "" where its line kept none.
	Call      string
	At        time.Time
	ToolAfter bool
	Tool      time.Time
	// Turn is the kind of the session's last event of HookTurns, TurnAt
	// when it came, TurnWhy its why, and Background how many background tasks it said still
	// run. Asked is the moment the reading speaks for: the read's now, or a
	// past snapshot's moment.
	Turn       string
	TurnAt     time.Time
	TurnWhy    string
	Background int
	Asked      time.Time
	// Refused is the refused call that turn ended on, nil for none.
	Refused *spec.RefusedCall
}

// RefusedNote says the session's last call was refused, "" where it was not
// or a tool has run since the turn that ended on it.
func (h *HookReading) RefusedNote() string {
	if h == nil || h.Refused == nil || h.Turn != HookTurnEnd || h.Tool.After(h.TurnAt) {
		return ""
	}
	return "its last call was refused, " + RefusedWords(*h.Refused)
}

// RefusedWords is when a call was refused, its tool and its rule.
func RefusedWords(r spec.RefusedCall) string {
	return r.At.UTC().Format("15:04Z") + " (" + r.Tool + "; " + cmp.Or(r.Rule, "rule not known") + ")"
}

// BackgroundReach is how long after a session's last event a turn's end
// with background tasks still reads as work: a shell running a gate or a
// subagent writing its records. Past it the session reads idle from that
// event, so a watcher or a server left running in the background does not
// keep a seat working for good.
const BackgroundReach = 30 * time.Minute

// Prompted is when a session the reading says is idle came to its prompt:
// its last turn's end, or its start, and a tool event after that, a
// subagent's among them, moves it on. The runtime's later nudge that the session
// sits idle moves nothing, and where no turn's end was read it is the last
// event's time.
func (h *HookReading) Prompted() time.Time {
	t := h.At
	if h.Turn != "" && h.Turn != HookTurnStart {
		t = h.TurnAt
	}
	if h.Tool.After(t) {
		t = h.Tool
	}
	return t
}

// backgroundWorks is whether a session at its prompt still works: its last
// turn ended on background tasks the runtime still runs, a shell or a subagent
// whose end wakes the session with its result, and it last did something
// within BackgroundReach of the moment asked about.
func (h *HookReading) backgroundWorks() bool {
	return h.Turn == HookTurnEnd && h.Background > 0 && !h.Asked.IsZero() && h.Asked.Sub(h.Prompted()) < BackgroundReach
}

// A Derived is a state and, for Unknown, what could not be read.
type Derived struct {
	State State
	Why   string
	// Note is what the runtime adds to a known state: why a session waits
	// (the list's waitingFor), or parked, a background session whose
	// process the supervisor stopped and whose conversation it keeps.
	Note string
	// Asks is what a permission prompt asks for, where the hook said it: the
	// call, which a lead can send the agent another route around.
	Asks string
	// Source is the runtime's reader that said a session's state: the hook
	// events, spec.SourceList or spec.SourceRecord. "" where no session
	// spoke: the ledger's word, a hold, or Unknown.
	Source string
}
