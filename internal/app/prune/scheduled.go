package prune

// The Engine's prune: the prune skein prune --apply makes, run by a
// fleet's rounds on a schedule, so a long run does not end at the disk floor
// with nothing freeing space.

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
)

// Scheduled is one round's look at the Engine's prune: the fleet's own
// roster, the projects on the machine, [disk] prune_every and
// prune_floor_every, whether the disk is below its floor now, and the plan
// over a roster's agents' folders, as skein prune makes it.
type Scheduled struct {
	Dirs     paths.Dirs
	Roster   string
	Registry Registry
	// Every and OnFloor are [disk] prune_every and prune_floor_every; Below
	// is whether a start or a job would wait on the disk floor now.
	Every, OnFloor time.Duration
	Below          bool
	Now            time.Time
	// Queued is the fleet's starts its round's plan queues on the disk
	// floor, and Waits when each began to wait there, kept across the
	// fleet's rounds: Run keeps it. JobWait is when the latest run waiting
	// on the floor began to wait, any project's (jobs.DiskWaitBegan). A wait
	// that began after the last prune makes one due now, whatever
	// prune_floor_every says.
	Queued  []string
	Waits   *map[string]time.Time
	JobWait func(paths.Dirs) (time.Time, error)
	// Plan is the plan over roster's agents' folders (ForRoster), with the
	// roster's own config: its scratch_days and the agents and kinds it names.
	Plan func(ctx context.Context, roster string) ([]Item, error)
	// Weights, when not nil, is what the last run weighed, which Plan's
	// weigh reads (Deps.Weigh): Run loads it from skein's state before it
	// plans and keeps it after. Said, when not nil, is told why a run is due
	// before it plans anything.
	Weights *Weights
	Said    func(why string)
	// Turn, when not nil, takes the fleet's turn for one delete, so a
	// round's plan never reads a folder half gone: false where ctx ended
	// first.
	Turn func(ctx context.Context) (release func(), ok bool)
}

// Due is why a prune is due now, "" where none is: the round's cheap look,
// which reads the mark the last prune wrote as it ended and keeps Waits,
// and walks nothing.
func (s Scheduled) Due() string {
	last, _ := agentdir.LastPruned(s.Dirs.State) //nolint:errcheck // a mark that does not read is zero, no prune yet, and the prune's end writes it again
	return Due(last, s.Below, s.Now, s.Every, s.OnFloor, s.asked())
}

// Next is when Due next says a prune is due by the clock alone (Next).
func (s Scheduled) Next() time.Time {
	last, _ := agentdir.LastPruned(s.Dirs.State) //nolint:errcheck // as Due's: zero, and one is due now
	return Next(last, s.Below, s.Every, s.OnFloor)
}

// Hold takes the machine's one Engine's prune for a prune Due says runs:
// agentdir.ErrPruning where another process's runs now, which this round
// leaves to it. It is let go too where ctx's step, the one the prune runs in
// and not the round that found it due, is left, once no delete of it is in
// flight: every fleet's prune plans every project's folders, so one let in
// beside a stuck delete would take up the same folder and be stuck there too.
func (s Scheduled) Hold(ctx context.Context) (release func(), err error) {
	release, err = agentdir.HoldPrune(s.Dirs.State)
	if err != nil {
		return nil, err
	}
	return step.Hold(ctx, release)
}

// Prune plans each roster's agents' folders, the fleet's own and every
// registered project's, a stopped fleet's too, and deletes what each plan
// says goes, each delete through Turn where it is set. It returns what went
// and what it could not do, and marks the prune as run at s.Now once it
// ended: a prune that ctx ended first (its bound, or the worker's end)
// writes no mark, so the next round prunes again, from the weights this one
// kept, and so does one that died. A run whose mark could not be written
// says so: every round would prune.
func (s Scheduled) Prune(ctx context.Context) (gone []Item, failed []string) {
	if s.Weights != nil {
		if err := s.Weights.Load(s.Dirs.State, s.Now); err != nil {
			failed = append(failed, "the weights the last prune kept could not be read, so every folder is walked: "+err.Error())
		}
	}
	for _, r := range s.rosters() {
		if ctx.Err() != nil {
			break
		}
		items, err := s.Plan(ctx, r)
		if err != nil {
			failed = append(failed, "the prune left "+r+"'s folders: "+err.Error())
			continue
		}
		items = slices.DeleteFunc(items, func(it Item) bool { return !it.Delete })
		went, errs := s.apply(ctx, items)
		for _, err := range errs {
			failed = append(failed, "not deleted: "+err.Error())
		}
		gone = append(gone, went...)
	}
	if s.Weights != nil {
		if err := step.Act(ctx, func(context.Context) error { return s.Weights.Save(s.Dirs.State) }); err != nil {
			failed = append(failed, "the prune's weights were not kept, so the next one walks every folder: "+err.Error())
		}
	}
	if ctx.Err() != nil {
		return gone, failed
	}
	if err := step.Act(ctx, func(context.Context) error { return agentdir.MarkPruned(s.Dirs.State, s.Now) }); err != nil {
		failed = append(failed, "the prune's mark was not written, so the next round prunes again: "+err.Error())
	}
	return gone, failed
}

// apply deletes items one at a time, each in the fleet's turn where Turn is
// set, and stops where ctx ends or its step is left: what went, and what
// could not.
func (s Scheduled) apply(ctx context.Context, items []Item) (went []Item, errs []error) {
	for _, it := range items {
		if ctx.Err() != nil {
			break
		}
		release := func() {}
		if s.Turn != nil {
			var ok bool
			if release, ok = s.Turn(ctx); !ok {
				break
			}
		}
		err := step.Act(ctx, func(context.Context) error { return errors.Join(Apply([]Item{it})...) })
		release()
		if errors.Is(err, step.ErrLeft) {
			break // it was not deleted, and nor is the rest
		}
		if err != nil {
			errs = append(errs, err)
		}
		went = append(went, it)
	}
	return went, errs
}

// Run prunes when Due, in the caller: it holds the machine's prune, says why
// it runs (Said) and prunes (Prune). A run not due, or one another process
// holds, returns neither and weighs nothing. A fleet's worker runs Due and
// Hold in its round and Prune beside it.
func (s Scheduled) Run(ctx context.Context) (gone []Item, failed []string) {
	why := s.Due()
	if why == "" {
		return nil, nil
	}
	release, err := s.Hold(ctx)
	if err != nil {
		return nil, nil
	}
	defer release()
	if s.Said != nil {
		s.Said(why)
	}
	return s.Prune(ctx)
}

// rosters are the fleet's own roster and every registered project's that
// reads, each once.
func (s Scheduled) rosters() []string {
	rosters := []string{s.Roster}
	if s.Registry == nil {
		return rosters
	}
	projects, _ := s.Registry.Projects(s.Dirs) //nolint:errcheck // an unread registry leaves the fleet's own roster
	for _, p := range projects {
		if p.Read && !slices.Contains(rosters, p.File) {
			rosters = append(rosters, p.File)
		}
	}
	return rosters
}
