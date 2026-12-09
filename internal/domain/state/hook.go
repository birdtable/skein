package state

import (
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hooked is the state the hook events say of a live session record's own
// session, and false where they say nothing: no reading, another
// session's, a session that ended, or a kind or why it does not know. Then
// the list or the records say.
func hooked(f Facts) (contract.Derived, bool) {
	h, r := f.Hook, f.Record
	if h == nil || r == nil || r.Err != nil || f.Alive != spec.Yes || h.Session == "" || h.Session != r.Record.SessionID {
		return contract.Derived{}, false
	}
	d, ok := contract.HookSays(h, f.HasTurn)
	if ok && f.StanddownSent == spec.Yes {
		d = contract.Derived{State: contract.StandingDown, Source: contract.SourceHook}
	}
	return d, ok
}
