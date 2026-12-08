package plan

import "github.com/dustin/go-humanize"

// QueuedAt is the word for a queued or waiting start: "queued" and its
// place, counted from 1, or "queued" alone where it has no place, as a
// start whose check waits for the Engine has none until it is checked.
func (a Action) QueuedAt() string {
	if a.Position < 1 {
		return "queued"
	}
	return "queued " + humanize.Ordinal(a.Position)
}
