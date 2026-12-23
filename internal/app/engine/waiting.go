package engine

import (
	"time"

	"github.com/birdtable/skein/internal/facts/unsent"
)

// EventsWaiting is how many events every fleet under state keeps until the
// Engine takes them in, and when the oldest was kept. They are files, so it
// reads with the Engine down; an error is unread, never none (R5).
func EventsWaiting(state string) (n int, oldest time.Time, err error) {
	return unsent.Waiting(state)
}
