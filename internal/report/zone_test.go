package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func amsterdam(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Skipf("no zone database here: %v", err)
	}
	return loc
}

// The report reads one zone, the one it was made in, its offset shown: the
// Markdown header and the --json form alike, though the spool keeps UTC
// (N-06). Over the night of 24 to 25 Oct 2026, when Amsterdam's clocks go
// from 03:00 CEST back to 02:00 CET, 02:30 happens twice; each time in the
// sections then carries its offset, and both are listed once.
//
// What it costs when this fails: a person in CEST reads 16:00Z for the
// 18:00 they asked for, or two queue waits at "02:30" that are an hour
// apart read as one.
func TestTheReportReadsOneZoneAcrossTheClockChange(t *testing.T) {
	loc := amsterdam(t)
	since := time.Date(2026, 10, 24, 18, 0, 0, 0, loc)
	now := time.Date(2026, 10, 25, 7, 30, 0, 0, loc)
	first := time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)  // 02:30 CEST
	second := time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC) // 02:30 CET
	r := Build(Inputs{Project: "acme", Since: since, Now: now,
		Agents: []Agent{{Name: "builder", Kind: "builder", State: contract.Idle, TranscriptErr: "no binding"}},
		Events: spec.SpoolRead{Events: []spec.SpoolEvent{
			e(first, "builder", spec.SpoolQueueHeld, map[string]any{"why": "cap 1 reached"}),
			e(second, "builder-2", spec.SpoolQueueHeld, map[string]any{"why": "cap 1 reached"}),
		}}})
	md := Markdown(r)
	if !strings.HasPrefix(md, "# acme, 24 Oct 18:00 +02:00 to 25 Oct 07:30 +01:00\n") {
		t.Errorf("the header is not local with its offsets:\n%s", md[:80])
	}
	for _, want := range []string{"- builder queued at 02:30 +02:00", "- builder-2 queued at 02:30 +01:00"} {
		if strings.Count(md, want) != 1 {
			t.Errorf("not once: %q in\n%s", want, md)
		}
	}
	if strings.Contains(md, "Z ") || strings.Contains(md, "Z\n") {
		t.Errorf("a UTC time is left in the Markdown:\n%s", md)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"since":"2026-10-24T18:00:00+02:00"`, `"until":"2026-10-25T07:30:00+01:00"`,
		`"held":"2026-10-25T02:30:00+02:00"`, `"held":"2026-10-25T02:30:00+01:00"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the JSON lacks %s:\n%s", want, b)
		}
	}
	if got := now.Sub(since); got != 14*time.Hour+30*time.Minute {
		t.Errorf("the span is %v, and 18:00 CEST to 07:30 CET is 14h30m", got)
	}
}

// A span that keeps one offset prints it once, in the header, and the
// times in the sections bare.
func TestASpanWithOneOffsetPrintsItOnce(t *testing.T) {
	loc := amsterdam(t)
	since := time.Date(2026, 10, 20, 18, 0, 0, 0, loc)
	now := time.Date(2026, 10, 21, 7, 30, 0, 0, loc)
	r := Build(Inputs{Project: "acme", Since: since, Now: now, Events: spec.SpoolRead{Events: []spec.SpoolEvent{
		e(time.Date(2026, 10, 21, 1, 0, 0, 0, time.UTC), "builder", spec.SpoolQueueHeld, nil),
	}}})
	md := Markdown(r)
	if !strings.HasPrefix(md, "# acme, 20 Oct 18:00 +02:00 to 21 Oct 07:30 +02:00\n") || !strings.Contains(md, "- builder queued at 03:00, still queued") {
		t.Errorf("one offset, shown once:\n%s", md)
	}
}
