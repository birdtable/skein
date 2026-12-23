package prune

import (
	"context"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// weighed is the name the agents' folders' weight is kept under, in the
// fleet's folder of skein's cache (facts/derived).
const weighed = "agents-disk.json"

// A Measured is what the agents' folders held when the Engine last weighed
// them, kept so status reads it and walks nothing. Unread is why the folder
// could not be listed at all.
type Measured struct {
	At     time.Time `json:"at"`
	Held   []Held    `json:"held,omitempty"`
	Unread string    `json:"unread,omitempty"`
}

// Weigh measures what each agent folder of fleet holds, as Said does, and
// keeps it as weighed at now. A folder that can't be listed is kept as
// unread, never as nothing held (R5). Once ctx ends it stops at the next item
// and keeps nothing: the weight before stays.
func Weigh(ctx context.Context, d paths.Dirs, fleet string, now time.Time) error {
	held, err := Measure(ctx, filepath.Join(d.State, fleet, "agents"), diskEntries)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	m := Measured{At: now.UTC(), Held: held}
	if err != nil {
		m.Unread = err.Error()
	}
	return derived.Keep(d, fleet, weighed, m)
}

// Kept is the measure Weigh kept for fleet; one never kept is
// fs.ErrNotExist.
func Kept(d paths.Dirs, fleet string) (Measured, error) {
	var m Measured
	err := derived.Read(d, fleet, weighed, &m)
	return m, err
}
