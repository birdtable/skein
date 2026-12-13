package cmd

// An up that hands the Engine anew a fleet it keeps for another command
// changes the worker's environment, and the Engine ends the worker it ran
// and starts one in the new: a Command the old worker took in between is
// cut mid-apply. So the up waits for the new worker before it ends.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// relistBound is how long an up waits for the Engine's new worker: a
// Command's bound. A test seam.
var relistBound = enginecmd.Bound(0) //nolint:gochecknoglobals // test seam: the wait's bound

// relistEvery is how often the wait reads the Engine's keeping.
const relistEvery = 100 * time.Millisecond

// keepAnew is keepIt, and where anew, the wait for the worker the Engine
// starts for f after the hand: one whose keeping began since.
func keepAnew(ctx context.Context, fl *crew, f *spec.Fleet, anew bool) {
	since := time.Now()
	keepIt(ctx, fl, f)
	if anew {
		relisted(ctx, fl.Dirs, f.Name, since)
	}
}

// relisted returns once the Engine of d keeps name with a worker it started
// at or after since, or relistBound on. A keeping that can't be read ends
// the wait at once: a wait fails open (R9), as up did before it.
func relisted(ctx context.Context, d paths.Dirs, name string, since time.Time) {
	if EngineLooks == nil || d.State == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, relistBound)
	defer cancel()
	look := EngineLooks(d.State)
	for {
		ks, err := look.Keeping(ctx)
		if err != nil {
			return
		}
		for _, k := range ks {
			if k.Fleet == name && !k.Since.Before(since) {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(relistEvery):
		}
	}
}
