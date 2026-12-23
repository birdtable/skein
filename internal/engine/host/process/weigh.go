package process

// What each owned fleet's agents hold in scratch and tmp, weighed by the
// Engine so status reads the last weight and walks nothing.

import (
	"context"
	"maps"
	"slices"
	"time"
)

// weighEvery is how often the agents' folders are weighed.
const weighEvery = 10 * time.Minute

// weighing has c.Weigh weigh each owned fleet's agents' folders, now and
// every weighEvery until ctx ends, and a fleet taken on since, at once: one
// fleet at a time, on this goroutine alone, and never through the writer,
// so a walk of a large folder holds one core at most and no request. A
// weigh that fails is said once until it changes, and the engine goes on
// (R9).
func (f *Fleets) weighing(ctx context.Context, c Config) {
	if c.Weigh == nil {
		return
	}
	tick := time.NewTicker(weighEvery)
	defer tick.Stop()
	last := map[string]string{}
	all := true
	for {
		for _, name := range slices.Sorted(maps.Keys(f.databases())) {
			if _, weighed := last[name]; weighed && !all {
				continue
			}
			if ctx.Err() != nil {
				return
			}
			weigh(ctx, c, name, last)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			all = true
		case <-f.taken:
			all = false
		}
	}
}

// weigh has c.Weigh weigh name's agents' folders, and says why it could
// not, once until why changes; last is each fleet's why from its last
// weigh, "" for none.
func weigh(ctx context.Context, c Config, name string, last map[string]string) {
	why := ""
	if err := c.Weigh(ctx, name); err != nil && ctx.Err() == nil {
		why = err.Error()
	}
	if was, ok := last[name]; why != "" && (!ok || why != was) {
		said(c.Say)("%s's agents' folders are not weighed: %s", name, why)
	}
	last[name] = why
}
