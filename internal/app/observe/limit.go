package observe

import (
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LimitedNote is an agent's note with its account's windows at now, read
// that the switcher read the account, and the reset it says. Derive gives a
// turn the account's usage limit ended the note "limit, reset unread"; this
// says the reset in its place, "limit, until 14:40Z", where it is read
// (contract.LimitAs), and the reset is zero where it is not. Any other note
// is as it was, with no reset.
func LimitedNote(note string, read bool, windows []spec.UsageWindow, now time.Time) (string, time.Time) {
	rest, limited := strings.CutPrefix(note, contract.LimitNote)
	if !limited {
		return note, time.Time{}
	}
	return contract.LimitAs(read, windows, now) + rest, contract.LimitUntil(read, windows, now)
}
