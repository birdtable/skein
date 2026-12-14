package prune

// The Engine's prune: the prune skein prune --apply makes, run by a
// fleet's rounds on a schedule, so a long run does not end at the disk floor
// with nothing freeing space.

import (
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/paths"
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
}

// Run prunes when Due: it marks the run in skein's state first, so one round
// on the machine prunes for every fleet, says why it runs (Said), then plans
// each roster's agents' folders, the fleet's own and every registered
// project's, a stopped fleet's too, and deletes what each plan says goes. It
// returns what went and what it could not do; a run not due returns neither
// and weighs nothing, and neither does one whose mark could not be written,
// which would prune every round.
func (s Scheduled) Run(ctx context.Context) (gone []Item, failed []string) {
	last, _ := agentdir.LastPruned(s.Dirs.State) //nolint:errcheck // a mark that does not read is zero, no prune yet, and the mark below writes it again
	why := Due(last, s.Below, s.Now, s.Every, s.OnFloor, s.asked())
	if why == "" || agentdir.MarkPruned(s.Dirs.State, s.Now) != nil {
		return nil, nil
	}
	if s.Said != nil {
		s.Said(why)
	}
	if s.Weights != nil {
		if err := s.Weights.Load(s.Dirs.State, s.Now); err != nil {
			failed = append(failed, "the weights the last prune kept could not be read, so every folder is walked: "+err.Error())
		}
	}
	for _, r := range s.rosters() {
		items, err := s.Plan(ctx, r)
		if err != nil {
			failed = append(failed, "the prune left "+r+"'s folders: "+err.Error())
			continue
		}
		items = slices.DeleteFunc(items, func(it Item) bool { return !it.Delete })
		for _, err := range Apply(items) {
			failed = append(failed, "not deleted: "+err.Error())
		}
		gone = append(gone, items...)
	}
	if s.Weights != nil {
		if err := s.Weights.Save(s.Dirs.State); err != nil {
			failed = append(failed, "the prune's weights were not kept, so the next one walks every folder: "+err.Error())
		}
	}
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
