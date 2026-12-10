package transcript

// How fast an agent's context rises, and since when it has stood past the
// share its roster warns at: read from its replies, newest first, as far
// back as the window or the climb needs and no further.

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// riseIn is the rise in paths, the newest of them that holds replies, as q
// asks, read through memo where it is not nil: nil where q's window is 0,
// or where it neither reads a rate nor stands past its share.
func riseIn(paths []string, q spec.ContextAsk, at time.Time, memo *Rises) *spec.ContextRise {
	if q.Window <= 0 {
		return nil
	}
	floor := int64(q.Limit) * int64(q.Share) / 100
	var best []spec.TranscriptReading
	for _, p := range paths {
		rs, err := memo.replies(p, at.Add(-q.Window), floor)
		if err == nil && len(rs) > 0 && (len(best) == 0 || rs[0].At.After(best[0].At)) {
			best = rs
		}
	}
	r := riseOf(best, at, q.Window, floor)
	if !r.Read && r.Since.IsZero() {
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

// riseOf is the rise of rs, newest first, at now over window, with its
// warning at floor tokens (0 for none).
func riseOf(rs []spec.TranscriptReading, now time.Time, window time.Duration, floor int64) spec.ContextRise {
	var out spec.ContextRise
	climb := rs
	for i := 1; i < len(rs); i++ {
		if compacted(rs[i], rs[i-1]) {
			climb = rs[:i]
			break
		}
	}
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
