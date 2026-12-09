package statusread

import (
	"context"
	"errors"
	"fmt"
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
	f, fails, err := n.failing(ctx, project)
	if err != nil {
		return NoticesReading{Unread: spec.NoticesUnread(err.Error())}
	}
	return NoticesReading{Failing: f, Fails: fails}
}

// failing is spec.FailingOf of project's open rows, waited for
// EngineDeadline at most, and why they were not read where they were not.
func (n Notices) failing(ctx context.Context, project string) (spec.NoticesFailing, bool, error) {
	open, err := inTime(ctx, func(ctx context.Context) ([]spec.Notice, error) {
		return n.Reads(n.State).OpenNotices(ctx, project)
	})
	if err != nil {
		return spec.NoticesFailing{}, false, fmt.Errorf("%s: %w", engineSilent, err)
	}
	f, fails := spec.FailingOf(open)
	return f, fails, nil
}

// Failing is the view's reading of a project, where list says whether the
// Engine owns its fleet: the notices to the operator that do not get
// through, nil while they do or for a fleet not on the list, and why they
// were not read where they were not, a list that can't be read among them.
func (n Notices) Failing(list func(state string) spec.FleetList) func(ctx context.Context, project string) (*spec.NoticesFailing, error) {
	return func(ctx context.Context, project string) (*spec.NoticesFailing, error) {
		handed, err := OnList(list, n.State, project)
		switch {
		case err != nil:
			return nil, fmt.Errorf("the Engine's list is unread: %w", err)
		case !handed:
			return nil, nil
		case n.Reads == nil:
			return nil, errors.New(engineSilent + ": this skein has no reader of its socket")
		}
		f, fails, err := n.failing(ctx, project)
		if err != nil || !fails {
			return nil, err
		}
		return &f, nil
	}
}

// Status is status's line, its times in loc, "" when there is none.
func (r NoticesReading) Status(loc *time.Location) string {
	return r.line(loc, "; the next is at ")
}

// Doctor is doctor's warning, without its "warning: ", "" when there is
// none.
func (r NoticesReading) Doctor(loc *time.Location) string {
	return r.line(loc, "; skein tries each again, the next at ")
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

// line is the reading's line, its times in loc: the failing line with next
// and the next try's time where a row is tried again, else why the rows
// were not read, "" when there is neither.
func (r NoticesReading) line(loc *time.Location, next string) string {
	switch {
	case !r.Fails:
		return r.Unread
	case r.Failing.Next.IsZero():
		return r.Failing.Line(loc)
	}
	return r.Failing.Line(loc) + next + r.Failing.NextAt(loc)
}
