package observe

import (
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LimitedNote is an agent's note with its account's windows at now, read
// that the switcher read the account. Derive gives a turn the account's
// usage limit ended the note "limit, reset unread"; this says the reset in
// its place, "limit, until 14:40Z", or drops it once no window is full
// (contract.LimitAs). Any other note is as it was.
func LimitedNote(note string, read bool, windows []spec.UsageWindow, now time.Time) string {
	rest, limited := strings.CutPrefix(note, contract.LimitNote)
	if !limited {
		return note
	}
	return strings.TrimPrefix(contract.LimitAs(read, windows, now)+rest, "; ")
}
