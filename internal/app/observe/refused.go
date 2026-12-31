package observe

import (
	"time"

	"github.com/birdtable/skein/internal/facts/refused"
)

// RefusedWrites is the writes skein-database refused in the day before now by
// any of databases, all where none is named, in one line; "" for none.
func RefusedWrites(state string, now time.Time, databases ...string) (string, error) {
	return refused.Said(state, now, databases...)
}
