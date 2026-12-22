package transcript

// How fast an agent's context rises, and since when its warning stands:
// past the share its roster warns at, or within spec.ContextWarnLead of its
// limit at the rate it rose, whichever came first. Read from its replies,
// newest first, as far back as the window or the climb needs and no
// further.

import (
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// riseIn is the rise in paths, the newest of them that holds replies, as q
// asks, read through memo where it is not nil: nil where q's window is 0,
// or where it neither reads a rate nor is warned.
func riseIn(paths []string, q spec.ContextAsk, at time.Time, memo *Rises) *spec.ContextRise {
	if q.Window <= 0 {
		return nil
	}
	floor := int64(q.Limit) * int64(q.Share) / 100
	half := int64(q.Limit) / 2
	readFloor := floor
	if half > 0 && (floor == 0 || half < floor) {
		readFloor = half
	}
	var best []spec.TranscriptReading
	unread := false
	for _, p := range paths {
		rs, err := memo.replies(p, at.Add(-q.Window), readFloor)
		unread = unread || err != nil
		if err == nil && len(rs) > 0 && (len(best) == 0 || rs[0].At.After(best[0].At)) {
			best = rs
		}
	}
	r := warnedRise(best, at, q.Window, floor, int64(q.Limit))
	// another file's warning stands; with none found, the unread one may hold it
	r.Unread = unread && r.Since.IsZero()
	if !r.Read && r.Since.IsZero() && !r.Unread {
		return nil
	}
	r.Share = q.Share
	return &r
}

// riseStop says when a read back has enough: past the window's start with
// the context under floor, or at the compaction before this climb.
func riseStop(from time.Time, floor int64) func(spec.TranscriptReading) bool {
	var newer *spec.TranscriptReading
	return func(r spec.TranscriptReading) bool {
		defer func() { newer = &r }()
		if newer != nil && compacted(r, *newer) {
			return true
		}
		return r.At.Before(from) && r.Context < floor
	}
}

// compacted is whether older, the reply before newer, held a quarter more
// context than newer: the drop a compaction makes, never a turn's.
func compacted(older, newer spec.TranscriptReading) bool {
	return older.Context*4 > newer.Context*5
}

// climbOf is rs, newest first, back to the compaction before the newest
// reply: the replies of this climb alone.
func climbOf(rs []spec.TranscriptReading) []spec.TranscriptReading {
	for i := 1; i < len(rs); i++ {
		if compacted(rs[i], rs[i-1]) {
			return rs[:i]
		}
	}
	return rs
}

// soonOf is when the climb of rs, newest first, first came within
// spec.ContextWarnLead of limit at the rate it rose then: at the first reply,
// oldest first, from which what was left of limit was no more than the
// lead at the rate over window up to that reply, the rate read over
// spec.ContextWarnSpan at least (the window, where it is shorter). Only the replies of the
// climb's newest run at half of limit or more are read, which the read back
// always holds whole, so the time it gives does not move from one round to
// the next. Zero where none came that near, or limit is 0.
func soonOf(rs []spec.TranscriptReading, window time.Duration, limit int64) time.Time {
	if limit <= 0 {
		return time.Time{}
	}
	run := climbOf(rs)
	for i, r := range run {
		if r.Context < limit/2 {
			run = run[:i]
			break
		}
	}
	lead := spec.ContextWarnLead.Minutes()
	// Replies close together say a burst, not a rate: a seat reading its brief
	// climbs thousands of tokens a minute for a minute. Only a stretch of
	// spec.ContextWarnSpan, or the whole window where it is shorter, is a rate.
	span := min(window, spec.ContextWarnSpan).Seconds()
	first := len(run) - 1
	for j, r := range slices.Backward(run) {
		for first > j && run[first].At.Before(r.At.Add(-window)) {
			first--
		}
		secs := r.At.Sub(run[first].At).Seconds()
		if first == j || secs <= 0 || secs < span {
			continue
		}
		perMinute := float64(r.Context-run[first].Context) * 60 / secs
		if perMinute > 0 && float64(limit-r.Context) <= perMinute*lead {
			return r.At
		}
	}
	return time.Time{}
}

// warnedRise is riseOf's rise, its Since the first of its share's date and
// soonOf's: the one date the climb is warned by, whichever came first.
func warnedRise(rs []spec.TranscriptReading, now time.Time, window time.Duration, floor, limit int64) spec.ContextRise {
	r := riseOf(rs, now, window, floor)
	if soon := soonOf(rs, window, limit); !soon.IsZero() && (r.Since.IsZero() || soon.Before(r.Since)) {
		r.Since = soon
	}
	return r
}

// riseOf is the rise of rs, newest first, at now over window, with its
// warning at floor tokens (0 for none).
func riseOf(rs []spec.TranscriptReading, now time.Time, window time.Duration, floor int64) spec.ContextRise {
	var out spec.ContextRise
	climb := climbOf(rs)
	if len(climb) == 0 {
		return out
	}
	if floor > 0 && climb[0].Context >= floor {
		out.Since = climb[0].At
		for _, r := range climb[1:] {
			if r.Context < floor {
				break
			}
			out.Since = r.At
		}
	}
	from, oldest := now.Add(-window), -1
	for i, r := range climb {
		if r.At.Before(from) {
			break
		}
		oldest = i
	}
	if oldest < 1 {
		return out
	}
	newest, first := climb[0], climb[oldest]
	if secs := newest.At.Sub(first.At).Seconds(); secs > 0 {
		out.PerMinute, out.Read = int(float64(newest.Context-first.Context)*60/secs), true
	}
	return out
}
