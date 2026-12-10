package cmd

import (
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// lateAnswers is engine.LateAnswers over the build's skein-engine rows, and
// nothing in a build that reads none, as a test's: the Engine's own lines
// say whether it runs.
func lateAnswers(d paths.Dirs, project string, now time.Time) []string {
	src, err := spec.WiredEvents(d.State)
	if err != nil {
		return nil
	}
	return engine.LateAnswers(src, project, now)
}
