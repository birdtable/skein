package statusread

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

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
		s := Events{Reads: func(string) spec.EngineReads { return r }, Deadline: deadline}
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

// eventRows is an Engine's event rows: what it holds, each given the kind
// asked, or why it does not answer.
type eventRows struct {
	spec.EngineReads
	rows  []spec.SpoolEvent
	err   error
	stuck chan struct{}
}

func (e eventRows) EventsOfKind(_ context.Context, _, kind string, _, _ time.Time) ([]spec.SpoolEvent, error) {
	if e.stuck != nil {
		<-e.stuck
	}
	for i := range e.rows {
		e.rows[i].Kind = kind
	}
	return e.rows, e.err
}
