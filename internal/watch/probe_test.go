package watch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// memProbes is a fleet's probe record held in memory.
type memProbes struct {
	rows    map[string]spec.ProbeState
	readErr error
}

func newMemProbes() *memProbes { return &memProbes{rows: map[string]spec.ProbeState{}} }

func (m *memProbes) PutProbe(_ context.Context, _ string, s spec.ProbeState) error {
	m.rows[s.Name] = s
	return nil
}

func (m *memProbes) Probes(context.Context, string) ([]spec.ProbeState, error) {
	if m.readErr != nil {
		return nil, m.readErr
	}
	out := make([]spec.ProbeState, 0, len(m.rows))
	for _, s := range m.rows {
		out = append(out, s)
	}
	return out, nil
}

// probeScript is a probe runner that answers each run with the next result,
// the last one again, and counts the runs.
type probeScript struct {
	results []spec.ProbeResult
	runs    int
}

func (s *probeScript) run(context.Context, spec.ProbeCmd) spec.ProbeResult {
	r := s.results[min(s.runs, len(s.results)-1)]
	s.runs++
	return r
}

var probeStart = time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // a read-only time

// probeLedger records the lines a round writes.
type probeLedger struct{ lines []spec.LedgerEntry }

func (l *probeLedger) AppendLedger(_ context.Context, _ string, e spec.LedgerEntry) error {
	l.lines = append(l.lines, e)
	return nil
}

func probeDisk(agent string) ProbeSpec {
	return ProbeSpec{Name: "disk", Argv: []string{"df", "-h"}, Every: 10 * time.Minute, Timeout: time.Second, Agent: agent}
}

func probeWiring(rec *memProbes, s *probeScript, led spec.LedgerAppender) ProbeWiring {
	return ProbeWiring{Known: probeKnown, Record: rec, Run: s.run, Ledger: led}
}

func probeKnown(agent string) bool { return agent == "hub" }

// probePass runs one round, mins minutes after probeStart.
func probePass(t *testing.T, rec *memProbes, s *probeScript, mins int) ([]Finding, []spec.LedgerEntry) {
	t.Helper()
	led := &probeLedger{}
	found := ProbeRound(t.Context(), "acme", []ProbeSpec{probeDisk("hub")}, probeWiring(rec, s, led), probeStart.Add(time.Duration(mins)*time.Minute))
	return found, led.lines
}

func TestAPassingProbeTellsNobodyAndWritesNothing(t *testing.T) {
	t.Parallel()
	s := &probeScript{results: []spec.ProbeResult{{Outcome: spec.ProbePassed}}}
	found, notes := probePass(t, newMemProbes(), s, 0)
	if len(found) != 0 || len(notes) != 0 || s.runs != 1 {
		t.Fatalf("found %v notes %v runs %d, want none, none, 1", found, notes, s.runs)
	}
}

func TestAFailureIsOneEpisodeWhateverItsExitCode(t *testing.T) {
	t.Parallel()
	rec := newMemProbes()
	s := &probeScript{results: []spec.ProbeResult{{Outcome: spec.ProbeFailed, Code: 1, Output: "full"}, {Outcome: spec.ProbeFailed, Code: 2, Output: "fuller"}}}
	first, notes := probePass(t, rec, s, 0)
	if len(first) != 1 || first[0].Agent != "hub" || len(notes) != 1 || notes[0].Action != spec.LedgerProbeFailed {
		t.Fatalf("first round: %v %v", first, notes)
	}
	same, _ := probePass(t, rec, s, 5) // not due: no run, the finding stands
	later, more := probePass(t, rec, s, 10)
	if s.runs != 2 || len(same) != 1 || len(later) != 1 || len(more) != 0 {
		t.Fatalf("runs %d, found %d then %d, notes %v", s.runs, len(same), len(later), more)
	}
	if first[0].Key() != later[0].Key() {
		t.Fatalf("a changed exit code is a new episode: %q then %q", first[0].Key(), later[0].Key())
	}
}

func TestAPassEndsTheEpisodeAndTheNextFailureIsNew(t *testing.T) {
	t.Parallel()
	rec := newMemProbes()
	s := &probeScript{results: []spec.ProbeResult{{Outcome: spec.ProbeFailed, Code: 1}, {Outcome: spec.ProbePassed}, {Outcome: spec.ProbeFailed, Code: 1}}}
	first, _ := probePass(t, rec, s, 0)
	if over, _ := probePass(t, rec, s, 10); len(over) != 0 {
		t.Fatalf("a pass left %v", over)
	}
	again, _ := probePass(t, rec, s, 20)
	if len(first) != 1 || len(again) != 1 || first[0].Key() == again[0].Key() {
		t.Fatalf("the failure after a pass is the same episode: %v %v", first, again)
	}
}

func TestAnUnreadRunWakesNobodyAndCountsForDoctor(t *testing.T) {
	t.Parallel()
	rec := newMemProbes()
	s := &probeScript{results: []spec.ProbeResult{{Outcome: spec.ProbeUnread, Why: "timed out"}}}
	found, notes := probePass(t, rec, s, 0)
	if len(found) != 0 || len(notes) != 1 || notes[0].Action != spec.LedgerProbeUnread {
		t.Fatalf("found %v notes %v", found, notes)
	}
	probePass(t, rec, s, 10)
	if got := ProbesUnread(mapRows(rec)); len(got) != 0 {
		t.Fatalf("two unread runs warned: %v", got)
	}
	probePass(t, rec, s, 20)
	if got := ProbesUnread(mapRows(rec)); len(got) != 1 {
		t.Fatalf("three unread runs in a row: doctor says %v", got)
	}
}

func mapRows(m *memProbes) []spec.ProbeState {
	out, _ := m.Probes(context.Background(), "")
	return out
}

func TestARestartKeepsTheDueTime(t *testing.T) {
	t.Parallel()
	rec := newMemProbes()
	s := &probeScript{results: []spec.ProbeResult{{Outcome: spec.ProbePassed}}}
	probePass(t, rec, s, 0)
	probePass(t, rec, s, 3) // a new watch over the same record: not due
	if s.runs != 1 {
		t.Fatalf("ran %d times, want 1", s.runs)
	}
}

func TestAnUnreadRecordRunsNothing(t *testing.T) {
	t.Parallel()
	rec := newMemProbes()
	rec.readErr = errors.New("down")
	s := &probeScript{results: []spec.ProbeResult{{Outcome: spec.ProbeFailed, Code: 1}}}
	found, notes := probePass(t, rec, s, 0)
	if s.runs != 0 || len(found) != 0 || len(notes) != 1 {
		t.Fatalf("runs %d found %v notes %v", s.runs, found, notes)
	}
}

func TestAProbeOfAnAgentTheRosterLacksIsLeftAlone(t *testing.T) {
	t.Parallel()
	s := &probeScript{results: []spec.ProbeResult{{Outcome: spec.ProbeFailed, Code: 1}}}
	found := ProbeRound(t.Context(), "acme", []ProbeSpec{probeDisk("builder-2")}, probeWiring(newMemProbes(), s, nil), probeStart)
	if s.runs != 0 || len(found) != 0 {
		t.Fatalf("runs %d found %v", s.runs, found)
	}
}
