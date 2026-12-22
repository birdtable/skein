package process

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// OwnRun is this Engine's run as the machine's database holds it: the last
// of the machine's runs is the one this start recorded (runs.go), and the
// one before it, where there is one, says when the Engine was last up
// (gap.go), and each database it holds open, its own Go memory (footprint.go)
// and what it has spent (cost.go), read now.
// Refused where the engine opened no machine's database.
func (f *Fleets) OwnRun(ctx context.Context) (spec.EngineOwnRun, error) {
	f.mu.Lock()
	runs, ok := f.machine.(spec.EngineRuns)
	f.mu.Unlock()
	if !ok || f.host == "" {
		return spec.EngineOwnRun{}, errors.New("this engine has no machine's database open, so its own run is not read")
	}
	all, err := runs.RunsOfEngine(ctx, f.host)
	if err != nil {
		return spec.EngineOwnRun{}, err
	}
	if len(all) == 0 {
		return spec.EngineOwnRun{}, errors.New("the machine's database holds no run of this engine yet")
	}
	this := all[len(all)-1]
	out := spec.EngineOwnRun{
		Contract: spec.DoorVersion, StartedAt: this.StartedAt, StartedBy: this.StartedBy,
		AtLogin: this.StartedBy == spec.EngineStartedByService,
	}
	if len(all) > 1 {
		out.Gap = &spec.EngineGap{From: all[len(all)-2].LastSeenAt, To: this.StartedAt}
	}
	if n := f.need.Load(); n != nil {
		out.NeededBy = n.why
		if n.why == "" {
			ends := n.ends
			out.RestsAt = &ends
		}
	}
	out.Databases = f.footprints(ctx)
	out.GoMemory = goMemory()
	out.Cost = ownCost(f.ownCPU)
	out.Processes = f.processes()
	return out, nil
}
