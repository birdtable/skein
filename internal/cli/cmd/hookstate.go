package cmd

// The hook events: status, the fleet commands and the plan take a live
// session's state from its last hook event first, as skein-engine's rows
// hold it.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hookDays is how far back a command asks for a session's last hook event:
// the day before, for a session that runs over midnight.
const hookDays = 24 * time.Hour

// readHooks is the last hook event of each matched session, from
// skein-engine's rows of the last hookDays, with why it did not answer.
func readHooks(d paths.Dirs, project string, found map[string][]spec.SessionRead) (map[string]*contract.HookReading, error) {
	rows := statusread.LastHooks{State: d.State, Reads: EngineReads}.For(project)
	return observe.RowHooks(context.Background(), rows, time.Now().Add(-hookDays), observe.SessionsOf(found)) //nolint:forbidigo // the report's callers hand it no context; the read has EngineDeadline
}

// hooksNote is the plan's line when the hook events were not read.
func (fl *crew) hooksNote() []string {
	if fl.report.hooksUnread == "" {
		return nil
	}
	return []string{fl.report.hooksUnread}
}

// withHooks is engine, what markEngine could not read, with the hook
// events' line, which says the Engine did not answer for both: said once.
func (r *StatusReport) withHooks(engine []string) []string {
	if !strings.HasPrefix(r.hooksUnread, "skein-engine did not answer") {
		return append(slices.DeleteFunc([]string{r.hooksUnread}, func(l string) bool { return l == "" }), engine...)
	}
	return append([]string{r.hooksUnread}, slices.DeleteFunc(engine, func(l string) bool { return strings.HasPrefix(l, "skein-engine did not answer") })...)
}
