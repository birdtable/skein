package contract

import (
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

// HookKinds are the kinds a session's last hook event is read from, and
// HookAfter the tool events read after it.
var (
	HookKinds = []string{HookSessionStart, HookSessionEnd, HookTurnStart, HookTurnEnd, HookTurnError, HookAttention} //nolint:gochecknoglobals // a table, read only
	HookAfter = []string{"tool.before", "tool.after", "tool.failed"}                                                 //nolint:gochecknoglobals // a table, read only
)

// hookWaits are the notes an attention's why gives a wait, in the session
// list's own words where it has them, so NeedOf reads the same from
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
// whether the session has had a turn, and false where it says nothing.
func HookSays(h *HookReading, hasTurn spec.Tri) (Derived, bool) {
	var d Derived
	switch h.Kind {
	case HookSessionStart, HookTurnEnd, HookTurnError:
		d.State = Idle
		switch {
		case hasTurn == spec.No:
			d.State = Starting
		case h.Kind == HookTurnError && h.Detail == TurnLimit:
			// the account's limit ended the turn: limited until its reset,
			// which the account's reading says (LimitAs)
			d.Note = LimitNote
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
		case h.Detail == "idle":
			// the runtime's own nudge that the session sat at its prompt
			d.State = Idle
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
