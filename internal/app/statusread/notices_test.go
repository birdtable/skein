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

func (unlisted) Read() ([]spec.Fleet, error) { return nil, errors.New("refused") }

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
