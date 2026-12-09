package statusread

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type listed []spec.Fleet

func (l listed) Read(context.Context) ([]spec.Fleet, error)     { return l, nil }
func (l listed) Hand(context.Context, spec.Fleet) (bool, error) { return false, nil }
func (l listed) Take(context.Context, string) (bool, error)     { return false, nil }

// onList is a list that holds acme.
func onList(string) spec.FleetList { return listed{{Name: "acme"}} }

// eventRows is an Engine's event rows: what it holds, each given the kind
// asked, or why it does not answer; ends notes when each read had to end by.
type eventRows struct {
	spec.EngineReads
	rows  []spec.SpoolEvent
	err   error
	stuck chan struct{}
	ends  *[]time.Time
}

func (e eventRows) EventsOfKind(ctx context.Context, _, kind string, _, _ time.Time) ([]spec.SpoolEvent, error) {
	if e.ends != nil {
		end, _ := ctx.Deadline()
		*e.ends = append(*e.ends, end)
	}
	if e.stuck != nil {
		<-e.stuck
	}
	for i := range e.rows {
		e.rows[i].Kind = kind
	}
	return e.rows, e.err
}

// An event source reads skein-engine's rows of the kind asked and nothing
// else; an Engine that does not answer, or not within the Deadline, is
// unread, never no events; no reader at all is an error.
//
// What it costs when this fails: a stopped Engine reads as a day with no
// refusals and no failures.
func TestEventsAreTheEnginesRowsOrUnread(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	read := func(r eventRows, deadline time.Duration) spec.SpoolRead {
		t.Helper()
		s := Events{List: onList, Reads: func(string) spec.EngineReads { return r }, Deadline: deadline}
		got, err := s.OfKind("acme", "notified", at, at.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := read(eventRows{rows: []spec.SpoolEvent{{ID: "a", TS: at}}}, 0)
	if len(got.Events) != 1 || got.Events[0].Kind != "notified" || len(got.Unread) != 0 {
		t.Errorf("the rows of one kind: %+v", got)
	}
	if got := read(eventRows{err: spec.ErrEngineDown}, 0); len(got.Events) != 0 || !strings.Contains(strings.Join(got.Unread, ""), spec.ErrEngineDown.Error()) {
		t.Errorf("an Engine down: %+v", got)
	}
	release := make(chan struct{})
	defer close(release)
	if got := read(eventRows{stuck: release}, time.Millisecond); !strings.Contains(strings.Join(got.Unread, ""), "no answer within 1ms") {
		t.Errorf("a stuck Engine: %+v", got)
	}
	if _, err := (Events{}).Between("acme", at, at); err == nil {
		t.Error("a source with no reader answers as if it had read")
	}
}

// What it costs when this fails: a day's events of every kind take longer
// than one kind's, and are read as none; or a hook waits past its budget.
func TestARowReadOfEveryKindIsGivenLonger(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var ends []time.Time
		s := Events{List: onList, Reads: func(string) spec.EngineReads { return eventRows{ends: &ends} }}
		at := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
		_, _ = s.Between("acme", at, at)
		_, _ = s.OfKind("acme", "turn.start", at, at)
		s.Deadline = time.Second
		_, _ = s.Between("acme", at, at)
		start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC) // a bubble's clock starts here and stands still
		var given []time.Duration
		for _, end := range ends {
			given = append(given, end.Sub(start))
		}
		if want := []time.Duration{everyKindDeadline, EngineDeadline, time.Second}; !slices.Equal(given, want) {
			t.Errorf("the reads were given %v, want %v", given, want)
		}
	})
}

// What it costs when this fails: a fleet the Engine does not own reads as
// having had no events, or one it keeps nothing of is said unread.
func TestAFleetNotOnTheListIsReadWhereItHasADatabase(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	db, err := paths.Dirs{State: state}.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(db), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	s := Events{
		State: state,
		List:  func(string) spec.FleetList { return listed{} },
		Reads: func(string) spec.EngineReads { return eventRows{rows: []spec.SpoolEvent{{ID: "b", TS: at}}} },
	}
	if rd, err := s.Between("acme", at, at); err != nil || len(rd.Events) != 1 {
		t.Errorf("a fleet with a database: %+v %v", rd.Events, err)
	}
	if rd, err := s.Between("tidy", at, at); err != nil || len(rd.Events) != 0 || len(rd.Unread) != 0 {
		t.Errorf("a fleet with none: %+v %v", rd, err)
	}
}
