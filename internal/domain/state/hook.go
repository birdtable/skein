package state

import (
	"github.com/birdtable/skein/internal/domain/state/contract"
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
	HookKinds = []string{HookSessionStart, HookSessionEnd, HookTurnStart, HookTurnEnd, HookTurnError, HookAttention}
	HookAfter = []string{"tool.before", "tool.after", "tool.failed"}
)

// hookWaits are the notes an attention's why gives a wait, in the session
// list's own words where it has them, so NeedOf reads the same from
// either.
var hookWaits = map[string]string{"permission": string(NeedPermission), "question": string(NeedQuestion), "elicitation": "elicitation"}

// hooked is the state the hook events say of a live session record's own
// session, and false where they say nothing: no reading, another
// session's, a session that ended, or a kind or why it does not know. Then
// the list or the records say.
func hooked(f Facts) (Derived, bool) {
	h, r := f.Hook, f.Record
	if h == nil || r == nil || r.Err != nil || f.Alive != spec.Yes || h.Session == "" || h.Session != r.Record.SessionID {
		return Derived{}, false
	}
	d, ok := hookSays(h, f.HasTurn)
	if ok && f.StanddownSent == spec.Yes {
		d = Derived{State: contract.StandingDown, Source: SourceHook}
	}
	return d, ok
}

// Past is the state an agent's last hook event at or before a past moment
// says it was in then, and false where it says nothing: a kind or why it
// does not know. A session that ended there is exited: nothing at that
// moment says whether it ran again.
func Past(h *HookReading) (Derived, bool) {
	if h == nil {
		return Derived{}, false
	}
	if h.Kind == HookSessionEnd {
		return Derived{State: contract.Exited, Source: SourceHook}, true
	}
	return hookSays(h, spec.Unread)
}

// hookSays is the state a session's last hook event h says, hasTurn
// whether the session has had a turn, and false where it says nothing.
func hookSays(h *HookReading, hasTurn spec.Tri) (Derived, bool) {
	var d Derived
	switch h.Kind {
	case HookSessionStart, HookTurnEnd, HookTurnError:
		d.State = contract.Idle
		if hasTurn == spec.No {
			d.State = contract.Starting
		}
	case HookTurnStart:
		d.State = contract.Working
	case HookAttention:
		switch note, wait := hookWaits[h.Detail]; {
		case h.ToolAfter:
			// a tool ran after it, so whatever it waited on was answered and
			// the turn goes on, a why skein does not know too (an account's
			// dialog): the list's wait from before it says nothing now
			d.State = contract.Working
		case h.Detail == "idle":
			// the runtime's own nudge that the session sat at its prompt
			d.State = contract.Idle
		case !wait:
			return Derived{}, false
		default:
			d.State, d.Note = contract.WaitingOnYou, note
		}
	default:
		return Derived{}, false
	}
	d.Source = SourceHook
	return d, true
}
