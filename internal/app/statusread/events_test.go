package statusread

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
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

// A read of one kind takes the lines of that kind alone where KindLines is
// set, so a busy day's other lines are not decoded, with the rows of the
// kind beside them; a read of every kind, and Between, take every line.
//
// What it costs when this fails: the forge shim and the hook's focus read
// decode a whole day's spool on every call, or read only one kind's lines
// where they asked for every kind.
func TestAReadOfOneKindTakesThatKindsLinesAlone(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	every, oneKind, row := spec.SpoolEvent{ID: "every", TS: at}, spec.SpoolEvent{ID: "kind", TS: at}, spec.SpoolEvent{ID: "row", TS: at.Add(time.Second)}
	var kinds, linesOf []string
	read := rowed{events: []spec.SpoolEvent{row}, kinds: &kinds}
	s := Events{
		Lines: spooled{every},
		KindLines: func(kind string) spec.EventSource {
			linesOf = append(linesOf, kind)
			return spooled{oneKind}
		},
		List:  func(string) spec.FleetList { return listed{{Name: "acme"}} },
		Reads: func(string) spec.EngineReads { return read },
	}
	ids := func(rd spec.SpoolRead) (out []string) {
		for _, e := range rd.Events {
			out = append(out, e.ID)
		}
		return out
	}
	if rd, err := s.OfKind("acme", "forge.call", at.Add(-time.Hour), at); err != nil || !slices.Equal(ids(rd), []string{"kind", "row"}) {
		t.Errorf("one kind: %v %v, want its lines and its rows", ids(rd), err)
	}
	if rd, err := s.OfKind("acme", "", at.Add(-time.Hour), at); err != nil || !slices.Equal(ids(rd), []string{"every", "row"}) {
		t.Errorf("every kind: %v %v, want every line", ids(rd), err)
	}
	if rd, err := s.Between("acme", at.Add(-time.Hour), at); err != nil || !slices.Equal(ids(rd), []string{"every", "row"}) {
		t.Errorf("Between: %v %v, want every line", ids(rd), err)
	}
	if !slices.Equal(linesOf, []string{"forge.call"}) {
		t.Errorf("KindLines asked for %v, want forge.call once", linesOf)
	}
}
