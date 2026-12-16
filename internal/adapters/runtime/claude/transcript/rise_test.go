package transcript

import (
	"slices"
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

// A climb is warned of by its share or by its minutes left at the rate it
// rose, whichever came first, and dated by that one: at 1,000 a minute the
// share comes with an hour still left, at 2,200 a minute the minutes come
// first, 3,000 tokens under the share. The date is the transcript's, so a
// later round, with more replies and the oldest past the window, reads the
// same one. Low use, under half the limit, and flat use are never warned
// of, however near the minutes would say.
//
// What it costs when this fails: a seat burning 2,000 tokens a minute is
// warned at its share with ten minutes left, too late to hand its work on,
// or it and its lead are told again each round as the rate moves.
func TestAClimbIsWarnedOfByItsShareOrItsMinutesLeftWhicheverComesFirst(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	const limit, floor, window = 300_000, 240_000, 10 * time.Minute
	// climb is a reply a minute up to now, rising perMinute from start.
	climb := func(now time.Time, minutes int, start, perMinute int64) []spec.TranscriptReading {
		var rs []spec.TranscriptReading
		for m := 0; m <= minutes; m++ {
			rs = append(rs, spec.TranscriptReading{At: now.Add(-time.Duration(m) * time.Minute), Context: start + int64(minutes-m)*perMinute})
		}
		return rs
	}
	slow := climb(now, 60, 190_000, 1000) // 240,000 at 10 minutes ago, 60 minutes left then
	if r := warnedRise(slow, now, window, floor, limit); !r.Since.Equal(now.Add(-10 * time.Minute)) {
		t.Errorf("at 1,000 a minute the share comes first, 10 minutes ago: %+v", r)
	}
	fast := climb(now, 60, 117_400, 2200) // 234,000 at 7 minutes ago, 66,000 left (30 minutes at that rate); 240,600 at 4
	first := warnedRise(fast, now, window, floor, limit)
	if !first.Since.Equal(now.Add(-7*time.Minute)) || first.PerMinute != 2200 {
		t.Fatalf("at 2,200 a minute the minutes come first, 7 minutes ago: %+v", first)
	}
	later := now.Add(10 * time.Minute)
	read := slices.DeleteFunc(climb(later, 70, 117_400, 2200), func(r spec.TranscriptReading) bool {
		return r.Context < limit/2 // what the read back leaves behind: before the window and under half
	})
	if r := warnedRise(read, later, window, floor, limit); !r.Since.Equal(first.Since) {
		t.Errorf("ten minutes on, past the share and the oldest replies left behind, the date moved: %s, then %s", first.Since, r.Since)
	}
	low := climb(now, 20, 20_000, 6000) // 140,000 now, under half: 26 minutes left at that rate
	if r := warnedRise(low, now, window, floor, limit); !r.Since.IsZero() {
		t.Errorf("a climb under half its limit is warned of: %+v", r)
	}
	flat := climb(now, 60, 220_000, 0)
	if r := warnedRise(flat, now, window, floor, limit); !r.Since.IsZero() {
		t.Errorf("flat use under the share is warned of: %+v", r)
	}
}

// A rate is read over ten minutes of replies at least: a seat reading its
// brief climbs 15,600 tokens a minute for a minute, and that is no warning.
// 100,000 of 200,000 at 400 a minute is never warned of; 190,000 at 500 a
// minute is, and a burst of a minute at the top of a slow climb is not.
//
// What it costs when this fails: a seat is told it has minutes left on a
// start-up reading, with hours left, and its lead acts on it.
func TestARateIsReadOverTenMinutesBeforeItWarns(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	const limit, window = 200_000, 30 * time.Minute
	// climb is a reply a minute up to now, ending at end and rising perMinute.
	climb := func(minutes int, end, perMinute int64) []spec.TranscriptReading {
		var rs []spec.TranscriptReading
		for m := 0; m <= minutes; m++ {
			rs = append(rs, spec.TranscriptReading{At: now.Add(-time.Duration(m) * time.Minute), Context: end - int64(m)*perMinute})
		}
		return rs
	}
	if r := warnedRise(climb(20, 100_000, 400), now, window, 0, limit); !r.Since.IsZero() {
		t.Errorf("100,000 of 200,000 at 400 a minute is warned of: %+v", r)
	}
	if r := warnedRise(climb(20, 190_000, 500), now, window, 0, limit); r.Since.IsZero() {
		t.Errorf("190,000 of 200,000 at 500 a minute is not warned of: %+v", r)
	}
	burst := climb(20, 100_000, 400)
	burst[0].Context += 14_000 // one reply 14,000 up, 14,000 a minute over the minute
	if r := warnedRise(burst, now, window, 0, limit); !r.Since.IsZero() {
		t.Errorf("a burst of one minute is warned of: %+v", r)
	}
}
