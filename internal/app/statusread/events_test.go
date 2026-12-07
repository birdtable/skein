package statusread

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type spooled []spec.SpoolEvent

func (s spooled) Between(string, time.Time, time.Time) (spec.SpoolRead, error) {
	return spec.SpoolRead{Events: s}, nil
}

type rowed struct {
	spec.EngineReads
	events []spec.SpoolEvent
	err    error
	kinds  *[]string
}

func (r rowed) EventsOfKind(_ context.Context, _, kind string, _, _ time.Time) ([]spec.SpoolEvent, error) {
	*r.kinds = append(*r.kinds, kind)
	return r.events, r.err
}

type listed []spec.Fleet

func (l listed) Read() ([]spec.Fleet, error)                    { return l, nil }
func (l listed) Hand(context.Context, spec.Fleet) (bool, error) { return false, nil }
func (l listed) Take(context.Context, string) (bool, error)     { return false, nil }

// An event only a row holds is read with the spool's, once, and an Engine
// that does not answer leaves the spool read, said in Behind and not in
// Unread, which would hold every note of a fleet whose Engine is down.
func TestEventsAreTheSpoolsWithTheRowsBeside(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	line := spec.SpoolEvent{ID: "a", TS: at}
	row := spec.SpoolEvent{ID: "b", TS: at.Add(-time.Minute)}
	var kinds []string
	read := rowed{events: []spec.SpoolEvent{line, row}, kinds: &kinds}
	s := Events{
		Lines: spooled{line},
		List:  func(string) spec.FleetList { return listed{{Name: "acme"}} },
		Reads: func(string) spec.EngineReads { return read },
	}
	ids := func(rd spec.SpoolRead) (out []string) {
		for _, e := range rd.Events {
			out = append(out, e.ID)
		}
		return out
	}
	rd, err := s.Between("acme", at.Add(-time.Hour), at)
	if err != nil || !slices.Equal(ids(rd), []string{"b", "a"}) || len(rd.Behind) != 0 {
		t.Errorf("an owned fleet: %v %+v %v", ids(rd), rd.Behind, err)
	}
	if rd, _ = s.OfKind("tidy", "turn.start", at.Add(-time.Hour), at); !slices.Equal(ids(rd), []string{"a"}) {
		t.Errorf("a fleet not on the list: %v", ids(rd))
	}
	read.err = errors.New("refused")
	if rd, _ = s.OfKind("acme", "turn.start", at.Add(-time.Hour), at); !slices.Equal(ids(rd), []string{"a"}) || len(rd.Unread) != 0 || len(rd.Behind) != 1 {
		t.Errorf("an Engine that does not answer: %v unread %v behind %v", ids(rd), rd.Unread, rd.Behind)
	}
	if !slices.Equal(kinds, []string{"", "turn.start"}) {
		t.Errorf("the rows were asked for %q", kinds)
	}
}

// deadlined notes how long each read of the rows was given.
type deadlined struct {
	spec.EngineReads
	given *[]time.Duration
}

func (d deadlined) EventsOfKind(ctx context.Context, _, _ string, _, _ time.Time) ([]spec.SpoolEvent, error) {
	end, _ := ctx.Deadline()
	*d.given = append(*d.given, time.Until(end))
	return nil, nil
}

// What it costs when this fails: a day's events of every kind take longer
// than one kind's, and are read as none; or a hook waits past its budget.
func TestARowReadOfEveryKindIsGivenLonger(t *testing.T) {
	t.Parallel()
	var given []time.Duration
	s := Events{
		Lines: spooled{},
		List:  func(string) spec.FleetList { return listed{{Name: "acme"}} },
		Reads: func(string) spec.EngineReads { return deadlined{given: &given} },
	}
	at := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	_, _ = s.Between("acme", at, at)
	_, _ = s.OfKind("acme", "turn.start", at, at)
	s.Deadline = time.Second
	_, _ = s.Between("acme", at, at)
	if len(given) != 3 || given[0] <= EngineDeadline || given[1] > EngineDeadline || given[2] > time.Second {
		t.Errorf("the reads were given %v", given)
	}
}

// What it costs when this fails: once no file holds events, a fleet the
// Engine does not own reads as having had none.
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
	var kinds []string
	read := rowed{events: []spec.SpoolEvent{{ID: "b", TS: at}}, kinds: &kinds}
	s := Events{
		State: state,
		Lines: spooled{},
		List:  func(string) spec.FleetList { return listed{} },
		Reads: func(string) spec.EngineReads { return read },
	}
	if rd, err := s.Between("acme", at, at); err != nil || len(rd.Events) != 1 {
		t.Errorf("a fleet with a database: %+v %v", rd.Events, err)
	}
	if rd, _ := s.Between("tidy", at, at); len(rd.Events) != 0 {
		t.Errorf("a fleet with none: %+v", rd.Events)
	}
	g := GuardRows{State: state, Project: "acme", List: s.List, Reads: s.Reads}
	if all, unread := g.With(t.Context(), at, at, nil); len(all) != 1 || unread != "" {
		t.Errorf("its guard decisions: %+v %q", all, unread)
	}
	if !slices.Equal(kinds, []string{"", spool.GuardDecision}) {
		t.Errorf("the rows were asked for %q", kinds)
	}
}
