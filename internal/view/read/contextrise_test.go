package read

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An agent's context rise is the climb since its last compaction over the
// window: tokens a minute between the oldest and newest replies in it, and
// since when the climb stands past the warning's floor. With fewer than two
// replies in the window it says nothing rather than guess, and a compaction
// starts the climb, and the floor's date, again.
//
// What it costs when this fails: status shows a rate that is not the
// session's, and an agent is warned twice for one climb or not again after a
// compaction.
func TestAContextRiseIsTheClimbSinceTheLastCompaction(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	at := func(minAgo int, ctx int64) spec.TranscriptReading {
		return spec.TranscriptReading{At: now.Add(-time.Duration(minAgo) * time.Minute), Context: ctx}
	}
	climb := []spec.TranscriptReading{at(0, 250_000), at(10, 230_000), at(20, 210_000), at(40, 180_000), at(60, 150_000)}
	if r := riseOf(climb, now, 30*time.Minute, 200_000); !r.Read || r.PerMinute != 2000 || !r.Since.Equal(now.Add(-20*time.Minute)) {
		t.Errorf("a climb of 40,000 in 20 minutes past 200,000 from 20 minutes ago: %+v", r)
	}
	if r := riseOf(climb, now, 30*time.Minute, 300_000); !r.Read || !r.Since.IsZero() {
		t.Errorf("a climb under its floor has no date past it: %+v", r)
	}
	compacted := []spec.TranscriptReading{at(0, 60_000), at(5, 40_000), at(10, 250_000), at(20, 240_000)}
	if r := riseOf(compacted, now, 30*time.Minute, 200_000); !r.Read || r.PerMinute != 4000 || !r.Since.IsZero() {
		t.Errorf("after a compaction the climb is the two replies since it, under the floor: %+v", r)
	}
	if r := riseOf([]spec.TranscriptReading{at(0, 250_000), at(45, 100_000)}, now, 30*time.Minute, 200_000); r.Read || !r.Since.Equal(now) {
		t.Errorf("one reply in the window is no rate: %+v", r)
	}
	if r := riseOf(nil, now, 30*time.Minute, 200_000); r.Read || !r.Since.IsZero() {
		t.Errorf("no reply is nothing: %+v", r)
	}
}

// Status says a rise as a person reads it, with the time left to the
// limit at that rate, and says nothing of one it did not read or that
// does not rise.
//
// What it costs when this fails: status prints a rate of 0, or a time left
// from a guess.
func TestStatusSaysARiseAndTheTimeLeftOnlyWhereItRises(t *testing.T) {
	t.Parallel()
	used := 240_000
	if got := riseText(&ContextRise{PerMinute: 2000, Read: true}, &used, 300_000); got != ", rising 2,000 a minute, about 30m left" {
		t.Errorf("got %q", got)
	}
	if got := riseText(&ContextRise{PerMinute: 500, Read: true}, &used, 300_000); got != ", rising 500 a minute, about 2h00m left" {
		t.Errorf("got %q", got)
	}
	if got := ContextText(&used, 300_000, &ContextRise{PerMinute: 2000, Read: true}); got != "context 240,000 of 300,000, rising 2,000 a minute, about 30m left" {
		t.Errorf("got %q", got)
	}
	if got := ContextText(nil, 0, nil); got != "context unread" {
		t.Errorf("got %q", got)
	}
	for _, r := range []*ContextRise{nil, {PerMinute: 2000}, {PerMinute: 0, Read: true}, {PerMinute: -10, Read: true}} {
		if got := riseText(r, &used, 300_000); got != "" {
			t.Errorf("%+v: got %q, want nothing", r, got)
		}
	}
}
