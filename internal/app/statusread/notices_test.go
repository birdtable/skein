package statusread

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// openRows is an Engine's open notice rows, or why it does not answer.
type openRows struct {
	spec.EngineReads
	rows []spec.Notice
	err  error
}

func (o openRows) OpenNotices(context.Context, string) ([]spec.Notice, error) { return o.rows, o.err }

type unlisted struct{ listed }

func (unlisted) Read(context.Context) ([]spec.Fleet, error) { return nil, errors.New("refused") }

// The view's reading is spec.FailingOf's of the Engine's rows for a fleet
// on its list: nil for a fleet not on it and while every notice goes, and
// why, naming what, where the list or the rows can't be read.
//
// What it costs when this fails: the view says nothing of notices that
// never reach the person, or of rows it never read.
func TestTheViewReadsTheFailingNoticesOfAFleetOnTheList(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 21, 22, 41, 0, 0, time.UTC)
	failed := spec.Notice{To: spec.NoticeToOperator, State: "failed", Tried: at, Err: "the ntfy channel answered 502 Bad Gateway", Due: at.Add(time.Minute)}
	reads := func(o openRows) func(string) spec.EngineReads { return func(string) spec.EngineReads { return o } }
	ctx := context.Background()

	f, err := Notices{Reads: reads(openRows{rows: []spec.Notice{failed}})}.Failing(onList)(ctx, "acme")
	if err != nil || f == nil || f.Count != 1 || f.Err != failed.Err {
		t.Errorf("failing: %+v, %v; want one failing", f, err)
	}
	if f, err := (Notices{Reads: reads(openRows{rows: []spec.Notice{failed}})}).Failing(onList)(ctx, "shop"); f != nil || err != nil {
		t.Errorf("not on the list: %+v, %v; want nothing", f, err)
	}
	if f, err := (Notices{Reads: reads(openRows{})}).Failing(onList)(ctx, "acme"); f != nil || err != nil {
		t.Errorf("none failing: %+v, %v; want nothing", f, err)
	}
	if _, err := (Notices{Reads: reads(openRows{err: errors.New("refused")})}).Failing(onList)(ctx, "acme"); err == nil || err.Error() != "skein-engine did not answer: refused" {
		t.Errorf("rows unread: %v", err)
	}
	unread := func(string) spec.FleetList { return unlisted{} }
	if _, err := (Notices{Reads: reads(openRows{})}).Failing(unread)(ctx, "acme"); err == nil || err.Error() != "the Engine's list is unread: refused" {
		t.Errorf("list unread: %v", err)
	}
}

// Doctor counts the notices to the operator that failed in the last day
// because no push channel is set, beside its line on those not delivered;
// a failure for another reason, or one older than a day, is not counted.
//
// What it costs when this fails: doctor says no channel is set and not
// what it cost, so a night of lost notices reads like a setting.
func TestDoctorCountsTheDaysNoticesLostToNoChannel(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 10, 22, 8, 0, 0, 0, time.UTC)
	row := func(err string, tried time.Time) spec.Notice {
		return spec.Notice{To: spec.NoticeToOperator, State: spec.NoticeFailed, Err: err, Tried: tried, Due: tried.Add(time.Minute)}
	}
	rows := openRows{rows: []spec.Notice{
		row(spec.NoticeNoChannel, now.Add(-time.Hour)),
		row(spec.NoticeNoChannel, now.Add(-23*time.Hour)),
		row(spec.NoticeNoChannel, now.Add(-25*time.Hour)),
		row("the ntfy channel answered 502 Bad Gateway", now.Add(-time.Hour)),
	}}
	n := Notices{Reads: func(string) spec.EngineReads { return rows }, Now: func() time.Time { return now }}
	got := n.Warnings(context.Background(), onList, "acme")
	if len(got) != 2 || got[1] != "2 notices to you failed in the last day because machine.toml's [notify] names no push channel" {
		t.Errorf("warnings = %q, want the failing line and the count of 2", got)
	}
	if got := (Notices{Reads: func(string) spec.EngineReads { return openRows{} }, Now: func() time.Time { return now }}).Warnings(context.Background(), onList, "acme"); len(got) != 0 {
		t.Errorf("none failing: %q, want no warning", got)
	}
	if got := NoChannelDay(1); got != "1 notice to you failed in the last day because machine.toml's [notify] names no push channel" {
		t.Errorf("one: %q", got)
	}
}

// Status warns that no notice reaches the operator only while the Engine
// runs the fleet, the roster has agents, tells a person and the machine
// names no channel.
//
// What it costs when this fails: status is quiet while every notice to the
// operator fails, or warns a project that chose to tell no person.
func TestStatusWarnsOfNoChannelOnlyWhileTheEngineRunsTheFleet(t *testing.T) {
	t.Parallel()
	const w = "machine.toml has no [notify] ntfy"
	for _, c := range []struct {
		handed bool
		agents int
		warn   string
		none   bool
		want   string
	}{
		{true, 2, w, false, w},
		{false, 2, w, false, ""},
		{true, 0, w, false, ""},
		{true, 2, w, true, ""},
		{true, 2, "", false, ""},
	} {
		if got := Channel(c.handed, c.agents, c.warn, c.none); got != c.want {
			t.Errorf("Channel(%v, %d, %q, %v) = %q, want %q", c.handed, c.agents, c.warn, c.none, got, c.want)
		}
	}
}
