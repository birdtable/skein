package loop

import (
	"maps"
	"testing"
	"testing/synctest"
	"time"

	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each event the stream lost is counted once, under its own name, at the
// audit that finds the agent otherwise than the events left it. What was
// told, what could not be read, a wait on a person and an event newer than
// the read are no miss.
//
// What it costs when this fails: the safety round is taken away on a count
// of zero that misses nothing only because it sees nothing, or never, for
// misses that were none.
func TestAnAuditCountsWhatNoEventTold(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		was   statecontract.State
		event string // heard an hour on, "" for none
		late  string // heard after the read began
		read  statecontract.State
		want  string
	}{
		"a turn's end lost":        {was: statecontract.Working, read: statecontract.Idle, want: spec.SpoolTurnEnd},
		"a turn's start lost":      {was: statecontract.Idle, read: statecontract.Working, want: spec.SpoolTurnStart},
		"a session's end lost":     {was: statecontract.Idle, read: statecontract.NotStarted, want: spec.SpoolSessionEnd},
		"a session's start lost":   {was: statecontract.NotStarted, read: statecontract.Idle, want: spec.SpoolSessionStart},
		"an end told, a turn lost": {was: statecontract.Working, event: spec.SpoolTurnEnd, read: statecontract.Working, want: spec.SpoolTurnStart},
		"a turn's end told":        {was: statecontract.Working, event: spec.SpoolTurnEnd, read: statecontract.Idle},
		"a subagent's tool":        {was: statecontract.Idle, event: spec.SpoolToolAfter, read: statecontract.Idle},
		"a session's end told":     {was: statecontract.Working, event: spec.SpoolSessionEnd, read: statecontract.NotStarted},
		"a session's start told":   {was: statecontract.NotStarted, event: spec.SpoolSessionStart, read: statecontract.Idle},
		"unread":                   {was: statecontract.Working, read: statecontract.Unknown},
		"waiting on a person":      {was: statecontract.Working, read: statecontract.WaitingOnYou},
		"moved during the read":    {was: statecontract.Working, late: spec.SpoolTurnStart, read: statecontract.Idle},
		"never read before":        {read: statecontract.Idle},
	} {
		a := NewAudit()
		if c.was != "" {
			a.Seed("builder-1", c.was, t0)
		}
		if c.event != "" {
			a.Heard("builder-1", c.event, t0.Add(time.Hour))
		}
		if c.was != "" { // a round between, the safety round's, is no belief of the audit's
			a.Seed("builder-1", c.read, t0.Add(2*time.Hour))
		}
		began := t0.Add(6 * time.Hour)
		if c.late != "" {
			a.Heard("builder-1", c.late, began.Add(time.Second))
		}
		a.Check("builder-1", c.read, began)
		if c.late == "" { // the same miss is not counted again
			a.Check("builder-1", c.read, began.Add(6*time.Hour))
		}
		want := map[string]int{}
		if c.want != "" {
			want[c.want] = 1
		}
		if got := a.Misses(); !maps.Equal(got, want) {
			t.Errorf("%s: counted %v, want %v", name, got, want)
		}
	}
}

// The audit comes due every 6 h while a session lives, whatever rounds run
// between; with none alive it has no timer, and its time starts again with
// the next session. Off has none.
//
// What it costs when this fails: a fleet at rest wakes for its audit, or
// each round puts the audit off and it never comes, or one whose round
// failed is not made for another 6 h.
func TestAnAuditComesDueWhileASessionLives(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		set, f := running(t)
		a := NewAudit()
		round := func(live bool, every time.Duration) { set.Set("audit", nil, a.Due(live, every, time.Now())) }
		round(true, 6*time.Hour)
		for range 5 {
			time.Sleep(time.Hour)
			round(true, 6*time.Hour)
		}
		time.Sleep(time.Hour)
		f.want(t, "6h, with a round each hour", " audit 6h0m0s")
		round(true, 6*time.Hour) // its round failed, so it is owed still
		f.want(t, "an audit not made", " audit 6h0m0s", " audit 6h0m0s")
		a.Ran()
		round(true, 6*time.Hour)
		time.Sleep(time.Hour)
		round(false, 6*time.Hour)
		time.Sleep(24 * time.Hour)
		f.want(t, "a day with no session", " audit 6h0m0s", " audit 6h0m0s")
		round(true, 6*time.Hour)
		time.Sleep(6 * time.Hour)
		f.want(t, "6h of a new session", " audit 6h0m0s", " audit 6h0m0s", " audit 37h0m0s")
		a.Ran()
		round(true, 0)
		time.Sleep(24 * time.Hour)
		f.want(t, "off", " audit 6h0m0s", " audit 6h0m0s", " audit 37h0m0s")
	})
}
