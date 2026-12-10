package cmd

// What doctor says of the Engine's compactions: one whose last run failed
// is a warning, its file left as it was, until a run after it succeeds.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// compactWarnings is doctor's warning for each of the Engine's compactions
// whose last run failed. Unread jobs are no line (R9: unread is not failed):
// an Engine not reached from here is said by doctor's other lines already.
func compactWarnings(ctx context.Context, d paths.Dirs) []string {
	if EngineLooks == nil || d.State == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, sizesWait)
	defer cancel()
	jobs, err := EngineLooks(d.State).Jobs(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, j := range jobs.Jobs {
		if j.Failed != "" {
			out = append(out, j.Name+": the last compaction failed, its file left as it was, at "+j.Failed)
		}
	}
	return out
}
