package hooks

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LeftOff is agent's newest NOW line, or, where it has none, the newest it wrote under
// the last name it had that has one. A former name may be another agent's since, so its
// logs after the day of the rename are not read: only a line the other wrote on that
// same day could be taken for this agent's.
func LeftOff(ctx context.Context, d paths.Dirs, src spec.RunSource, files []string, project, agent string) (runlog.Line, bool, error) {
	now, ok, err := runlog.Now(ctx, src, files, agent)
	if ok || err != nil {
		return now, ok, err
	}
	dir, err := d.Agent(project, agent)
	if err != nil {
		return runlog.Line{}, false, err
	}
	names, err := agentdir.FormerNames(dir)
	if err != nil {
		return runlog.Line{}, false, fmt.Errorf("the names it had before: %w", err)
	}
	for _, was := range names {
		if now, ok, err = runlog.Now(ctx, src, runlog.Until(files, was.Until), was.Name); ok || err != nil {
			return now, ok, err
		}
	}
	return runlog.Line{}, false, nil
}
