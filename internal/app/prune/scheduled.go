package prune

// The Engine's prune: the prune skein prune makes, run by a
// fleet's rounds on a schedule, so a long run does not end at the disk floor
// with nothing freeing space.

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/clock"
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
	// Began is when the fleet's loop began, which holds back a prune the disk
	// does not wait for (calm); zero holds none back. Clock, when not nil, is
	// the time as a run ends, Now without it.
	Began time.Time
	Clock func() time.Time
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
	// Walk, when not nil, is the run's context for its walk, in place of the
	// most of its time (walking).
	Walk func(ctx context.Context) (context.Context, context.CancelFunc)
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

// Due is why a prune is due now, "" where none is, or where one is held back
// (notBefore): the round's cheap look, which reads the marks the last prune
// wrote as it ended and keeps Waits, and walks nothing.
func (s Scheduled) Due() string {
	last, cut := s.marks()
	asked := s.asked()
	why := Due(last, s.Below, s.Now, s.Every, s.OnFloor, asked)
	if why == "" || s.Now.Before(notBefore(last, cut, s.Began, s.Every, s.Below || asked.At.After(last))) {
		return ""
	}
	if cut.After(last) {
		why += "; it goes on from what the one cut at " + clock.HM(cut) + " walked"
	}
	return why
}

// Next is when Due next says a prune is due by the clock alone (Next), or when
// one held back may begin.
func (s Scheduled) Next() time.Time {
	last, cut := s.marks()
	next := Next(last, s.Below, s.Every, s.OnFloor)
	if at := notBefore(last, cut, s.Began, s.Every, s.Below); at.After(next) {
		return at
	}
	return next
}

// marks are when the last prune ran and when one was last cut. A cut later
// than now is a clock set back, and holds nothing.
func (s Scheduled) marks() (last, cut time.Time) {
	last, _ = agentdir.LastPruned(s.Dirs.State) //nolint:errcheck // a mark that does not read is zero, no prune yet, and the prune's end writes it again
	cut, _ = agentdir.LastCut(s.Dirs.State)     //nolint:errcheck // one that does not read holds nothing back, and the next cut writes it again
	if cut.After(s.Now) {
		cut = time.Time{}
	}
	return last, cut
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
// ended. A prune whose time ran out, or that the worker's end stopped, answers
// why (cut) and is marked as cut, so another goes on cutPause later from the
// weights this one kept; one that died writes neither, and the next round
// prunes again. A run whose mark could not be written says so: every round
// would prune.
//
// The walk ends before ctx's own time does (walking), and what it had judged
// by then is deleted in the rest: what goes is always walked fresh, so a run
// that deleted nothing would leave the next the same walk.
func (s Scheduled) Prune(ctx context.Context) (gone []Item, failed []string, cut error) {
	if s.Weights != nil {
		if err := s.Weights.Load(s.Dirs.State, s.Now); err != nil {
			failed = append(failed, "the weights the last prune kept could not be read, so every folder is walked: "+err.Error())
		}
	}
	walk, end := s.walking(ctx)
	defer end()
	for _, r := range s.rosters() {
		if cut = walk.Err(); cut != nil {
			break
		}
		items, err := s.Plan(walk, r)
		if cut = walk.Err(); err != nil && cut == nil {
			failed = append(failed, "the prune left "+r+"'s folders: "+err.Error())
			continue
		}
		if err == nil {
			cut = nil // the walk's time ran out once this plan was whole
		}
		items = slices.DeleteFunc(items, func(it Item) bool { return !it.Delete })
		went, errs := s.apply(ctx, items)
		for _, err := range errs {
			failed = append(failed, "not deleted: "+err.Error())
		}
		gone = append(gone, went...)
	}
	if cut == nil {
		cut = ctx.Err()
	}
	return gone, append(failed, s.keep(ctx, cut != nil)...), cut
}

// walking is ctx for the walk, Walk's where it is set: nine tenths of the time
// ctx has left, the last for deleting what the walk judged.
func (s Scheduled) walking(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.Walk != nil {
		return s.Walk(ctx)
	}
	return mostOf(ctx)
}

// mostOf is ctx with nine tenths of the time it has left, ctx's own end where
// it has no limit.
func mostOf(ctx context.Context) (context.Context, context.CancelFunc) {
	by, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, by.Add(-time.Until(by)/10))
}

// keep writes the prune's weights and how it ended, cut or done, and answers
// each folder it left out and what could not be written.
func (s Scheduled) keep(ctx context.Context, cut bool) (failed []string) {
	if s.Weights != nil {
		failed = s.Weights.leftOut()
		if err := step.Act(ctx, func(context.Context) error { return s.Weights.Save(s.Dirs.State, !cut) }); err != nil {
			failed = append(failed, "the prune's weights were not kept, so the next one walks every folder: "+err.Error())
		}
	}
	mark, at, lost := agentdir.MarkPruned, s.Now, "the prune's mark was not written, so the next round prunes again: "
	if cut {
		mark, lost = agentdir.MarkCut, "that the prune was cut was not kept, so the next round prunes again: "
		if s.Clock != nil {
			at = s.Clock()
		}
	}
	if err := step.Act(ctx, func(context.Context) error { return mark(s.Dirs.State, at) }); err != nil {
		failed = append(failed, lost+err.Error())
	}
	return failed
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
	gone, failed, _ = s.Prune(ctx) //nolint:errcheck // a cut is marked, and Due says the next goes on from it
	return gone, failed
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
