package process

// The size limit: a database whose file is past its rule's MaxBytes has its
// oldest rows deleted, step by step, until what it holds is under the
// limit, and the compaction after the sweep gives the file's space back.
// The file's size, which the operator sees, says whether to start; the
// rows' used bytes, which fall as soon as a delete is checkpointed, say
// when to stop.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// sizeStep is one step of the size limit: delete what was written before
// cutoff, and say what went.
type sizeStep func(ctx context.Context, cutoff time.Time) ([]spec.Swept, error)

// overSize is whether the database a backup names file is past limit:
// false where limit is 0, the Engine has no Sizer, or the size can't be
// read, which is said.
func overSize(c Config, file string, limit int64) bool {
	sizer, ok := c.Databases.(Sizer)
	if limit <= 0 || !ok {
		return false
	}
	n, err := sizer.Size(file)
	if err != nil {
		said(c.Say)("%s's size is not read, so its size limit is not held: %v", file, err)
		return false
	}
	return n > limit
}

// A sizeLimit is one database's size limit as a sweep holds it: used says
// what it holds, limit how much it may, and steps delete what was written
// before a cut-off, in order: each step runs back from keep, keeping half as
// far back each time, down to least, before the next step starts, so the
// first step's rows (skein's outside calls) go before any of the next's.
type sizeLimit struct {
	name        string
	used        spec.UsedSizer
	limit       int64
	keep, least time.Duration
	at          time.Time
	steps       []sizeStep
}

// toSize deletes l's oldest rows until it holds l.limit bytes or fewer,
// says where the rows the steps may delete were not enough, and is how many
// rows went.
func toSize(ctx context.Context, c Config, l sizeLimit) (deleted int64) {
	say := said(c.Say)
	n, err := l.used.UsedBytes(ctx)
	for _, step := range l.steps {
		for window := l.keep / 2; err == nil && n > l.limit && window >= l.least; window /= 2 {
			var swept []spec.Swept
			swept, err = step(ctx, l.at.Add(-window))
			for _, s := range swept {
				deleted += s.Deleted
			}
			if err != nil {
				break
			}
			n, err = l.used.UsedBytes(ctx)
		}
	}
	switch {
	case err != nil:
		say("%s's database was not brought under its size limit, %s: %v", l.name, mib(l.limit), err)
	case n > l.limit:
		say("%s's database holds %s, past its size limit of %s, with only the rows of the last %s left that a sweep may delete", l.name, mib(n), mib(l.limit), l.least)
	}
	return deleted
}

// trimStep is the size limit's step over es's rows of skein's outside
// calls, where es trims them: none where it does not.
func trimStep(es any) []sizeStep {
	tr, ok := es.(spec.EdgeTrimmer)
	if !ok {
		return nil
	}
	return []sizeStep{func(ctx context.Context, cutoff time.Time) ([]spec.Swept, error) {
		s, err := tr.TrimEdges(ctx, cutoff)
		return []spec.Swept{s}, err
	}}
}

// mib is n bytes in MiB, for the Engine's log.
func mib(n int64) string { return fmt.Sprintf("%d MiB", n>>20) }

// sizeRule is rule as a size step's ledger lines name it: what it kept and
// why.
func sizeRule(rule spec.SweepRule, cutoff, at time.Time) spec.SweepRule {
	rule.KeepDays = int(at.Sub(cutoff) / (24 * time.Hour))
	rule.From = fmt.Sprintf("the size limit, its file past %s", mib(rule.MaxBytes))
	return rule
}
