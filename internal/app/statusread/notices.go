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
	// Now is the clock doctor's last day is counted back from, time.Now
	// when nil.
	Now func() time.Time
}

// NoticesReading is whether the notices to the operator get through:
// those that do not, or why the rows were not read. The zero value says
// nothing: a fleet not on the Engine's list, or every notice delivered.
type NoticesReading struct {
	Failing spec.NoticesFailing
	Fails   bool
	Unread  string
	open    []spec.Notice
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
	open, err := n.open(ctx, project)
	if err != nil {
		return NoticesReading{Unread: spec.NoticesUnread(err.Error())}
	}
	f, fails := spec.FailingOf(open)
	return NoticesReading{Failing: f, Fails: fails, open: open}
}

// open is project's open rows, waited for EngineDeadline at most, and why
// they were not read where they were not.
func (n Notices) open(ctx context.Context, project string) ([]spec.Notice, error) {
	open, err := inTime(ctx, func(ctx context.Context) ([]spec.Notice, error) {
		return n.Reads(n.State).OpenNotices(ctx, project)
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", engineSilent, err)
	}
	return open, nil
}

// failing is spec.FailingOf of project's open rows, and why they were not
// read where they were not.
func (n Notices) failing(ctx context.Context, project string) (spec.NoticesFailing, bool, error) {
	open, err := n.open(ctx, project)
	if err != nil {
		return spec.NoticesFailing{}, false, err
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
		handed, err := OnList(ctx, list, n.State, project)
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

// Warnings is doctor's warnings for project, where list says the Engine
// owns its fleet: the notices not delivered, and how many of them failed
// in the last day for want of a push channel. None for a fleet not on the
// list, or a list that can't be read, which doctor says of its own.
func (n Notices) Warnings(ctx context.Context, list func(state string) spec.FleetList, project string) []string {
	handed, err := OnList(ctx, list, n.State, project)
	if err != nil {
		return nil
	}
	r := n.Read(ctx, handed, project)
	var out []string
	if w := r.Doctor(time.Local); w != "" {
		out = append(out, w)
	}
	now := time.Now
	if n.Now != nil {
		now = n.Now
	}
	if c := spec.NoChannelSince(r.open, now().Add(-24*time.Hour)); c > 0 {
		out = append(out, NoChannelDay(c))
	}
	return out
}

// NoChannelDay is doctor's count of the notices to the operator that failed
// in the last day because machine.toml names no push channel.
func NoChannelDay(count int) string {
	noun := "notices"
	if count == 1 {
		noun = "notice"
	}
	return fmt.Sprintf("%d %s to you failed in the last day because machine.toml's [notify] names no push channel", count, noun)
}

// Channel is status's warning that no notice reaches the operator, while
// the Engine runs the fleet (handed): warning, the channel's own words for
// a machine whose [notify] names none (spec.Channel.Warning). ""
// for a fleet the Engine does not run, a roster with no agents (kinds
// counted), one that tells no person ([notify] operator = "none"), or a
// machine that names a channel, as plan.NoChannel says it to doctor.
func Channel(handed bool, agents int, warning string, none bool) string {
	if !handed || agents == 0 || none {
		return ""
	}
	return warning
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
