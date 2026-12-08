package read

// How fast an agent's context rises, and since when it has stood past the
// share its roster warns at: read from its replies, newest first, as far
// back as the window or the climb needs and no further.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A ContextRise is how an agent's context rose over a window: PerMinute
// tokens a minute between the oldest and newest replies in it since the
// last compaction, and Read false where fewer than two replies say, which
// is unread, never 0. Since is when its climb reached the floor it was
// asked about, zero where its context is under it.
type ContextRise struct {
	PerMinute int       `json:"perMinute"`
	Read      bool      `json:"-"`
	Since     time.Time `json:"pastWarnSince,omitzero"`
}

// ContextRiseOf is the agent's ContextRise at now over window, from the
// transcript ContextNow reads, with floor the context its warning is at (0
// for none).
func ContextRiseOf(homes []string, dir string, b *spec.Binding, session string, others map[string]bool, now time.Time, window time.Duration, floor int64) ContextRise {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return ContextRise{}
	}
	var best []spec.TranscriptReading
	for _, f := range agentMains(homes, dir, b, session, others) {
		rs, err := rd.ReadReplies(f.path, riseStop(now.Add(-window), floor))
		if err == nil && len(rs) > 0 && (len(best) == 0 || rs[0].At.After(best[0].At)) {
			best = rs
		}
	}
	return riseOf(best, now, window, floor)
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

// riseOf is the ContextRise of rs, newest first, at now over window.
func riseOf(rs []spec.TranscriptReading, now time.Time, window time.Duration, floor int64) ContextRise {
	var out ContextRise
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

// RiseText is how status says r beside an agent's context of used tokens of
// limit: ", rising 2,900 a minute, about 20m left", and "" where the rise
// is unread or nothing rises.
func RiseText(r *ContextRise, used *int, limit int) string {
	if r == nil || !r.Read || r.PerMinute <= 0 {
		return ""
	}
	s := ", rising " + config.Thousands(r.PerMinute) + " a minute"
	if used != nil && limit > *used {
		m := (limit - *used) / r.PerMinute
		left := fmt.Sprintf("%dm", m)
		if m >= 60 {
			left = fmt.Sprintf("%dh%02dm", m/60, m%60)
		}
		s += ", about " + left + " left"
	}
	return s
}
