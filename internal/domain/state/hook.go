package state

import (
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hooked is the state the hook events say of a live session record's own
// session, and false where they say nothing: no reading, another
// session's, a session that ended, or a kind or why it does not know. Then
// the list or the records say, as they do where the events say working and
// the record has been idle since the last of them: the event that ended the
// turn was lost.
func hooked(f Facts) (contract.Derived, bool) {
	h, r := f.Hook, f.Record
	if h == nil || r == nil || r.Err != nil || f.Alive != spec.Yes || h.Session == "" || h.Session != r.Record.SessionID {
		return contract.Derived{}, false
	}
	d, ok := contract.HookSays(h, f.HasTurn)
	if ok && d.State == contract.Working && d.Note == "" && idleSince(r.Record, h) {
		return contract.Derived{}, false
	}
	if ok && f.StanddownSent == spec.Yes {
		d = contract.Derived{State: contract.StandingDown, Source: contract.SourceHook}
	}
	return d, ok
}

// idleSince is whether r says its session went idle after h's last event. A
// record that does not say when says no. Background work, the one working
// state with a note, outlasts an idle prompt, so its caller does not ask.
func idleSince(r spec.Session, h *contract.HookReading) bool {
	since := r.Since()
	return r.Status == spec.StatusIdle && !since.IsZero() && since.After(h.At) && since.After(h.Tool) && since.After(h.TurnAt)
}
