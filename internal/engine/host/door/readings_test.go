package door

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

func newReadings(now *time.Time) *readings {
	return &readings{now: func() time.Time { return *now }, by: map[string]*fleetReading{}}
}

// Ten pages of one fleet read the one reading the worker put: each is told
// the same bytes and the same time, and none of them builds another.
//
// What it costs when this fails: every page rebuilds the fleet's reading, as
// each command does today.
func TestTenPagesCostOneReading(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	now := at.Add(2 * time.Second)
	h := newReadings(&now)
	h.put(spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(`{"n":1}`), World: []byte(`{}`)})
	for range 10 {
		got := h.read("acme")
		if got.None || got.Stale || got.Rebuilding || string(got.Report) != `{"n":1}` || !got.At.Equal(at) {
			t.Fatalf("a page read %+v, want the one reading held", got)
		}
	}
	h.put(spec.EngineReadingPut{Project: "acme", At: at.Add(time.Second), Report: []byte(`{"n":2}`)})
	if got := h.read("acme"); string(got.Report) != `{"n":2}` {
		t.Errorf("a put after the reads left %s, want the new reading", got.Report)
	}
}

// A fleet with no reading is None, and a reading older than the limit is
// handed out stale, saying so.
//
// What it costs when this fails: a command takes an empty or an old reading
// for a current one, and shows a fleet under every limit it did not read (R5).
func TestAReadingNoneOrStaleSaysSo(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	now := at
	h := newReadings(&now)
	if got := h.read("acme"); !got.None || got.Report != nil {
		t.Errorf("a fleet with no reading read %+v, want None and nothing else", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	if got := h.read("acme"); !got.None {
		t.Errorf("a build begun with no reading before it read %+v, want None", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(`{}`)})
	now = at.Add(spec.ReadingStaleAfter + time.Second)
	if got := h.read("acme"); !got.Stale || got.None {
		t.Errorf("a reading past the limit read %+v, want Stale", got)
	}
}

// A build begun leaves the reading before it as it was, rebuilding; a build
// that failed leaves it too, saying why; a whole one clears both.
//
// What it costs when this fails: a failed build drops the last reading, or
// hides that the one a command reads is not the newest.
func TestABuildBeginningOrFailingKeepsTheReadingBefore(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	now := at
	h := newReadings(&now)
	h.put(spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(`{"n":1}`)})
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	if got := h.read("acme"); !got.Rebuilding || string(got.Report) != `{"n":1}` {
		t.Errorf("a build begun read %+v, want the reading before, rebuilding", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", Failed: "the launcher did not answer"})
	if got := h.read("acme"); got.Rebuilding || got.Failed == "" || string(got.Report) != `{"n":1}` {
		t.Errorf("a failed build read %+v, want the reading before and why", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", At: at.Add(time.Second), Report: []byte(`{"n":2}`)})
	if got := h.read("acme"); got.Failed != "" || got.Rebuilding || string(got.Report) != `{"n":2}` {
		t.Errorf("a whole build read %+v, want the new reading and no failure", got)
	}
}

// A reading built before a Command of its fleet was applied is handed out
// stale, however young, so status reads live; one built after it is
// current again, and another fleet's reading is left as it was.
//
// What it costs when this fails: a status run just after a person's own
// stop, send or start shows the fleet as it was before it.
func TestAReadingBuiltBeforeTheLastCommandIsStale(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC)
	now := at
	h := newReadings(&now)
	h.put(spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(`{"n":1}`)})
	h.put(spec.EngineReadingPut{Project: "tidy", At: at, Report: []byte(`{"n":1}`)})
	now = at.Add(time.Second)
	h.applied("acme")
	now = at.Add(2 * time.Second)
	if got := h.read("acme"); !got.Stale || got.None {
		t.Errorf("a reading built before acme's last command read %+v, want Stale", got)
	}
	if got := h.read("tidy"); got.Stale {
		t.Errorf("acme's command made tidy's reading stale: %+v", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", Building: true})
	if got := h.read("acme"); !got.Stale {
		t.Errorf("a build begun made the reading before the command current: %+v", got)
	}
	h.put(spec.EngineReadingPut{Project: "acme", At: now, Report: []byte(`{"n":2}`)})
	if got := h.read("acme"); got.Stale || string(got.Report) != `{"n":2}` {
		t.Errorf("a reading built after the command read %+v, want it current", got)
	}
}

// Each Command answered tells the readings its fleet before its caller can
// read the answer; the machine's Command, fleet "", tells nothing.
//
// What it costs when this fails: a command's caller runs status before the
// reading is marked behind, and is shown the fleet as it was.
func TestAnAnsweredCommandMarksItsFleetsReadingBehind(t *testing.T) {
	t.Parallel()
	c := newCommands(time.Now)
	var told []string
	c.applied = func(fleet string) { told = append(told, fleet) }
	for _, fleet := range []string{"acme", ""} {
		h := &held{cmd: spec.EngineCommand{ID: "id-" + fleet, Fleet: fleet}, done: make(chan struct{})}
		c.byID[h.cmd.ID] = h
		if err := c.answer(spec.EngineApplied{ID: h.cmd.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 1 || told[0] != "acme" {
		t.Errorf("told %q, want acme alone", told)
	}
}
