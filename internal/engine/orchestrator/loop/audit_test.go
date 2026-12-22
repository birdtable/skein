package loop

import (
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each event the stream lost is counted once, under its own name, by the
// audit that finds the agent otherwise than the events left it and finds it
// so again a minute later. What was told, or told late, what could not be
// read, a wait on a person, a compaction and what the Engine said it lost
// are no miss.
//
// What it costs when this fails: the safety round is taken away on a count
// of zero that misses nothing only because it sees nothing, or never, for
// misses that were none.
func TestAnAuditCountsWhatNoEventTold(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	const (
		lost      = "the Engine lost some"
		compacted = spec.SpoolSessionStart + " " + spec.SourceCompact
		resumed   = spec.SpoolSessionStart + " resume"
	)
	for name, c := range map[string]struct {
		was    statecontract.State
		events []string // heard before the audit, a start with its source
		late   string   // heard after the audit's read began
		read   statecontract.State
		again  statecontract.State // a minute later, "" for read
		want   string
	}{
		"a turn's end lost":        {was: statecontract.Working, read: statecontract.Idle, want: spec.SpoolTurnEnd},
		"a turn's start lost":      {was: statecontract.Idle, read: statecontract.Working, want: spec.SpoolTurnStart},
		"a session's end lost":     {was: statecontract.Idle, read: statecontract.NotStarted, want: spec.SpoolSessionEnd},
		"a session's start lost":   {was: statecontract.NotStarted, read: statecontract.Idle, want: spec.SpoolSessionStart},
		"an end told, a turn lost": {was: statecontract.Working, events: []string{spec.SpoolTurnEnd}, read: statecontract.Working, want: spec.SpoolTurnStart},
		"killed, then resumed":     {was: statecontract.Working, events: []string{resumed}, read: statecontract.Idle},
		"a turn's end told":        {was: statecontract.Working, events: []string{spec.SpoolTurnEnd}, read: statecontract.Idle},
		"a subagent's tool":        {was: statecontract.Idle, events: []string{spec.SpoolToolAfter}, read: statecontract.Idle},
		"a session's end told":     {was: statecontract.Working, events: []string{spec.SpoolSessionEnd}, read: statecontract.NotStarted},
		"a session's start told":   {was: statecontract.NotStarted, events: []string{spec.SpoolSessionStart + " startup"}, read: statecontract.Idle},
		"compacted in a turn":      {was: statecontract.Working, events: []string{spec.SpoolCompactBefore, compacted}, read: statecontract.Working},
		"compacting at its prompt": {was: statecontract.Idle, events: []string{spec.SpoolCompactBefore}, read: statecontract.Working},
		"compacted at its prompt":  {was: statecontract.Idle, events: []string{spec.SpoolCompactBefore, compacted}, read: statecontract.Idle},
		"unread":                   {was: statecontract.Working, read: statecontract.Unknown},
		"waiting on a person":      {was: statecontract.Working, read: statecontract.WaitingOnYou},
		"moved during the read":    {was: statecontract.Working, late: spec.SpoolTurnStart, read: statecontract.Idle, again: statecontract.Working},
		"told a moment late":       {was: statecontract.Working, late: spec.SpoolTurnEnd, read: statecontract.Idle},
		"right a minute later":     {was: statecontract.Working, read: statecontract.Idle, again: statecontract.Working},
		"never read before":        {read: statecontract.Idle},
		lost:                       {was: statecontract.Working, events: []string{lost}, read: statecontract.Idle},
	} {
		a := NewAudit()
		at := t0
		if c.was != "" {
			a.Read("builder-1", c.was, at, false)
		}
		for _, e := range c.events {
			at = at.Add(time.Hour)
			if e == lost {
				a.Lost(at)
				a.Read("builder-1", c.was, at.Add(-time.Second), false) // a round begun before
				continue
			}
			kind, source, _ := strings.Cut(e, " ")
			a.Heard("builder-1", kind, source, at)
		}
		if c.was != "" { // a round between, the safety round's, is no belief of the audit's
			a.Read("builder-1", c.read, at.Add(time.Hour), false)
			a.Read("builder-1", c.read, at.Add(2*time.Hour), false)
		}
		began := t0.Add(6 * time.Hour)
		a.Read("builder-1", c.read, began, true)
		if got := a.Told().Misses; got != 0 {
			t.Errorf("%s: %d counted on one look", name, got)
		}
		if c.late != "" {
			a.Heard("builder-1", c.late, "", began.Add(time.Second))
		}
		if c.again == "" {
			c.again = c.read
		}
		got := []string{a.Read("builder-1", c.again, began.Add(30*time.Second), false), a.Read("builder-1", c.again, began.Add(time.Minute), false)}
		if got[0] != "" || got[1] != c.want {
			t.Errorf("%s: missed %q half a minute on and %q at a minute, want none and %q", name, got[0], got[1], c.want)
		}
		for i := range 3 { // the same miss is not counted again
			a.Read("builder-1", c.again, began.Add(time.Duration(6+i)*time.Hour), true)
		}
		want := map[string]int{}
		if c.want != "" {
			want[c.want] = 1
		}
		if told := a.Told(); !maps.Equal(told.ByEvent, want) || told.Misses != len(want) {
			t.Errorf("%s: counted %d, %v, want %v", name, told.Misses, told.ByEvent, want)
		}
	}
}

// The audit comes due every 6 h while a session lives, whatever rounds run
// between; with none alive it has no timer, and its time starts again with
// the next session. One whose round failed is owed. An agent it doubts has
// a timer of its own, a minute on. Off has none.
//
// What it costs when this fails: a fleet at rest wakes for its audit, or
// each round puts the audit off and it never comes, or one whose round
// failed is not made for another 6 h.
func TestAnAuditComesDueWhileASessionLives(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const six = 6 * time.Hour
		set, f := running(t)
		a := NewAudit()
		round := func(live bool, every time.Duration) { set.Set("audit", nil, a.Due(live, every, time.Now())) }
		round(true, six)
		for range 5 {
			pass(time.Hour)
			if a.Owed(six, time.Now()) {
				t.Error("owed before its time")
			}
			round(true, six)
		}
		pass(time.Hour)
		want := []string{" audit 6h0m0s"}
		f.want(t, "6h, with a round each hour", want...)
		if !a.Owed(six, time.Now()) {
			t.Error("its time came, and it is not owed")
		}
		round(true, six) // its round failed, so it is owed still
		pass(time.Second)
		want = append(want, " audit 6h0m0s")
		f.want(t, "an audit not made", want...)

		a.Read("builder-1", statecontract.Working, time.Now(), false)
		a.Read("builder-1", statecontract.Idle, time.Now(), true)
		a.Ran(time.Now())
		round(true, six)
		pass(time.Minute)
		want = append(want, "builder-1 audit 6h1m1s")
		f.want(t, "an agent it doubts", want...)
		a.Read("builder-1", statecontract.Idle, time.Now(), false)
		if told := a.Told(); told.Audits != 1 || told.Misses != 1 || told.LastAt == nil {
			t.Errorf("told %+v, want one audit and one miss", told)
		}

		round(false, six)
		pass(24 * time.Hour)
		f.want(t, "a day with no session", want...)
		round(true, six)
		pass(six)
		want = append(want, " audit 36h1m1s")
		f.want(t, "6h of a new session", want...)
		round(true, 0)
		pass(24 * time.Hour)
		f.want(t, "off", want...)
		if a.Owed(0, time.Now()) {
			t.Error("owed though it is off")
		}
	})
}

// An event taken in after a newer one moves nothing: a turn's end that
// waited while the Engine was down does not end the turn begun since.
//
// What it costs when this fails: each restart of the Engine leaves an audit
// that counts a turn's start, which was told.
func TestAnEventTakenInLateMovesNoNewerOne(t *testing.T) {
	t.Parallel()
	a := NewAudit()
	t0 := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	a.Heard("builder-1", spec.SpoolTurnStart, "", t0.Add(time.Minute))
	a.Heard("builder-1", spec.SpoolTurnEnd, "", t0)
	for i := range 3 {
		a.Read("builder-1", statecontract.Working, t0.Add(time.Duration(2+i)*time.Minute), true)
	}
	if told := a.Told(); told.Misses != 0 {
		t.Errorf("counted %v, want none", told.ByEvent)
	}
}
