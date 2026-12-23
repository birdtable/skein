package watch

import (
	"slices"
	"strings"
	"testing"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
)

// An agent whose context stands past its warning's share is one finding
// for the climb: it and its lead are told, one note each, saying the one
// thing to do; the climb's date is its episode, so the next round tells
// no one again, and a later climb, after a compaction, is told anew. Under
// the share there is nothing, and an agent under the operator tells only
// itself.
//
// What it costs when this fails: a lead holding its lane's calls compacts
// before it writes its queue down, or every round costs it a turn near
// its limit.
func TestAContextPastItsShareIsToldToTheAgentAndItsLeadOnceAClimb(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	climb := now.Add(-4 * time.Minute)
	a := Agent{Name: "builder-2", Parent: "hub", State: contract.Working, ContextPast: climb,
		ContextWords: "context 245,000 of 300,000, rising 2,900 a minute, about 18m left", WarnShare: 80, PastShare: true}
	near := func(fs []Finding) []Finding {
		return slices.DeleteFunc(fs, func(f Finding) bool { return f.Kind != ContextNear })
	}
	fs := near(Assess(a, nil, now, Defaults))
	if len(fs) != 1 || fs[0].Kind != ContextNear || !slices.Equal(fs[0].told(), []string{"hub", "builder-2"}) || fs[0].Operator ||
		!strings.Contains(fs[0].Detail, "past its 80% warning: write the queue state to the run log now") {
		t.Fatalf("found %+v", fs)
	}
	if again := near(Assess(a, nil, now.Add(time.Minute), Defaults)); again[0].Key() != fs[0].Key() {
		t.Errorf("the same climb is a new episode a round later: %s, then %s", fs[0].Key(), again[0].Key())
	}
	next := a
	next.ContextPast = now.Add(time.Hour)
	if later := near(Assess(next, nil, now.Add(2*time.Hour), Defaults)); later[0].Key() == fs[0].Key() {
		t.Errorf("a climb after a compaction is the same episode: %s", later[0].Key())
	}
	under := a
	under.ContextPast = time.Time{}
	if got := near(Assess(under, nil, now, Defaults)); len(got) != 0 {
		t.Errorf("under its share: %+v", got)
	}
	top := a
	top.Parent = formation.Operator
	if got := near(Assess(top, nil, now, Defaults)); len(got) != 1 || !slices.Equal(got[0].told(), []string{"builder-2"}) {
		t.Errorf("an agent under the operator: %+v", got)
	}
}

// A climb the round has just seen is "near its context limit", not "for 0m": a
// duration of nothing reads as a fault of the line, to the agent it is told to.
func TestAContextFindingAMinuteOldOrLessSaysNoDuration(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	f := Finding{Agent: "builder-2", Kind: ContextNear, Since: now.Add(-20 * time.Second), Detail: "context 245,000 of 300,000"}
	if got, want := f.Line(now), "builder-2 near its context limit: context 245,000 of 300,000"; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
	if got, want := f.Line(now.Add(4*time.Minute)), "builder-2 near its context limit for 4m: context 245,000 of 300,000"; got != want {
		t.Errorf("line %q, want %q", got, want)
	}
}

// A context warned of by its minutes left, before its share, says so and
// the minutes, and its share coming later is the same climb: the note
// already sent is not sent again. A climb warned of by its share says its
// share.
//
// What it costs when this fails: a seat burning fast is told the wrong
// reason or nothing of its minutes, or it and its lead are told twice for
// one climb.
func TestAContextWarnedOfByItsMinutesSaysThemAndItsShareLaterTellsNoOneAgain(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	a := Agent{Name: "builder-2", Parent: "hub", State: contract.Working, ContextPast: now.Add(-2 * time.Minute), WarnShare: 80,
		ContextWords: "context 235,800 of 300,000, rising 2,200 a minute, about 29m left", ContextLeft: 29 * time.Minute, LeftRead: true}
	near := func(a Agent) []Finding {
		return slices.DeleteFunc(Assess(a, nil, now, Defaults), func(f Finding) bool { return f.Kind != ContextNear })
	}
	fs := near(a)
	if len(fs) != 1 || !strings.Contains(fs[0].Detail, "about 29m left, within its 30m warning at this rate: write the queue state to the run log now") {
		t.Fatalf("warned of by its minutes: %+v", fs)
	}
	past := a
	past.PastShare, past.ContextWords = true, "context 240,600 of 300,000, rising 2,200 a minute, about 26m left"
	again := near(past)
	if len(again) != 1 || again[0].Key() != fs[0].Key() || !strings.Contains(again[0].Detail, "past its 80% warning") {
		t.Errorf("its share later is another episode or says no share: %+v, then %+v", fs, again)
	}
}

// A climb dated by its minutes left says "within its 30m warning at this
// rate" only while the minutes left now are within the 30: 100,000 of 200,000
// at 400 a minute has four hours left, and says when it was warned instead;
// 190,000 at 500 a minute has 20 minutes, and says the minutes.
//
// What it costs when this fails: a lead reads "within its 30m warning" beside
// "about 4h04m left" and trusts neither, or sends the seat to hand over its
// work with hours to spare.
func TestTheThirtyMinuteWordsAreSaidOnlyWhileThirtyMinutesRemain(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	a := Agent{Name: "builder-2", Parent: "hub", State: contract.Working, ContextPast: now.Add(-4 * time.Minute), WarnShare: 80, ContextWords: "context"}
	detail := func(a Agent) string {
		for _, f := range Assess(a, nil, now, Defaults) {
			if f.Kind == ContextNear {
				return f.Detail
			}
		}
		return ""
	}
	a.ContextLeft, a.LeftRead = 250*time.Minute, true // 100,000 of 200,000 at 400 a minute
	if d := detail(a); strings.Contains(d, "30m warning") || !strings.Contains(d, "came within 30m of its limit at an earlier rate") {
		t.Errorf("hours left: %q", d)
	}
	a.ContextLeft = 20 * time.Minute // 190,000 of 200,000 at 500 a minute
	if d := detail(a); !strings.Contains(d, "within its 30m warning at this rate") {
		t.Errorf("20 minutes left: %q", d)
	}
	a.LeftRead = false // a rate not read says nothing of the minutes now
	if d := detail(a); strings.Contains(d, "30m warning") {
		t.Errorf("minutes unread: %q", d)
	}
}
