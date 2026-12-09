package statusread

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Notices is where a fleet's notice rows are read from, for skein's state
// folder State, through the reader Reads gives: the rows of a fleet the
// Engine owns, which its worker sends.
type Notices struct {
	State string
	Reads func(state string) spec.EngineReads
}

// NoticesReading is whether the notices to the operator get through:
// those that do not, or why the rows were not read. The zero value says
// nothing: a fleet not on the Engine's list, or every notice delivered.
type NoticesReading struct {
	Failing spec.NoticesFailing
	Fails   bool
	Unread  string
}

// Read is project's reading where handed says the fleet is on the Engine's
// list, its answer waited for EngineDeadline at most.
func (n Notices) Read(ctx context.Context, handed bool, project string) NoticesReading {
	switch {
	case !handed:
		return NoticesReading{}
	case n.Reads == nil:
		return NoticesReading{Unread: spec.NoticesUnread(engineSilent + ": this skein has no reader of its socket")}
	}
	open, err := inTime(ctx, func(ctx context.Context) ([]spec.Notice, error) {
		return n.Reads(n.State).OpenNotices(ctx, project)
	})
	if err != nil {
		return NoticesReading{Unread: spec.NoticesUnread(engineSilent + ": " + err.Error())}
	}
	f, fails := spec.FailingOf(open)
	return NoticesReading{Failing: f, Fails: fails}
}

// Status is status's line, its times in loc, "" when there is none.
func (r NoticesReading) Status(loc *time.Location) string {
	if !r.Fails {
		return r.Unread
	}
	if r.Failing.Next.IsZero() {
		return r.Failing.Line(loc)
	}
	return r.Failing.Line(loc) + "; the next is at " + r.Failing.NextAt(loc)
}

// Doctor is doctor's warning, without its "warning: ", "" when there is
// none.
func (r NoticesReading) Doctor(loc *time.Location) string {
	if !r.Fails {
		return r.Unread
	}
	if r.Failing.Next.IsZero() {
		return r.Failing.Line(loc)
	}
	return r.Failing.Line(loc) + "; skein tries each again, the next at " + r.Failing.NextAt(loc)
}

// Warnings is doctor's warning for project, where list says the Engine
// owns its fleet: none for a fleet not on it, or a list that can't be read,
// which doctor says of its own.
func (n Notices) Warnings(ctx context.Context, list func(state string) spec.FleetList, project string) []string {
	handed, err := OnList(list, n.State, project)
	if err != nil {
		return nil
	}
	if w := n.Read(ctx, handed, project).Doctor(time.Local); w != "" {
		return []string{w}
	}
	return nil
}
