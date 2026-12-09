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
// is unread, never 0. Since is when its climb reached Share percent of its
// limit, zero where its context is under it.
type ContextRise struct {
	PerMinute int       `json:"perMinute"`
	Read      bool      `json:"-"`
	Since     time.Time `json:"pastWarnSince,omitzero"`
	Share     int       `json:"warnShare"`
}

// PastSince is when r's climb passed its share: zero for a nil r or one
// under it.
func (r *ContextRise) PastSince() time.Time {
	if r == nil {
		return time.Time{}
	}
	return r.Since
}

// WarnShare is the share r's warning is at, 0 for a nil r.
func (r *ContextRise) WarnShare() int {
	if r == nil {
		return 0
	}
	return r.Share
}

// A RiseAt is when a rise is read, over how long a Window back, and the
// warning: at Share percent of a Limit of tokens.
type RiseAt struct {
	Now          time.Time
	Limit, Share int
	Window       time.Duration
}

// ContextRiseOf is the agent's ContextRise as at says, from the transcript
// ContextNow reads: nil where it neither reads a rate nor stands past the
// share.
func ContextRiseOf(homes []string, dir string, b *spec.Binding, session string, others map[string]bool, at RiseAt) *ContextRise {
	rd, err := spec.WiredTranscripts()
	now, window, share := at.Now, at.Window, at.Share
	if err != nil || window <= 0 {
		return nil
	}
	floor := int64(at.Limit) * int64(share) / 100
	var best []spec.TranscriptReading
	for _, f := range agentMains(homes, dir, b, session, others) {
		rs, err := rd.ReadReplies(f.Path, riseStop(now.Add(-window), floor))
		if err == nil && len(rs) > 0 && (len(best) == 0 || rs[0].At.After(best[0].At)) {
			best = rs
		}
	}
	r := riseOf(best, now, window, floor)
	if !r.Read && r.Since.IsZero() {
		return nil
	}
	r.Share = share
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

// ContextText is how status says an agent's context of used tokens of
// limit, rising by r: "context 240,873 of 300,000, rising 2,900 a minute,
// about 20m left"; "context unread" where used is nil.
func ContextText(used *int, limit int, r *ContextRise) string {
	ctx := "context unread"
	if used != nil {
		ctx = "context " + config.Thousands(*used)
	}
	if limit > 0 {
		ctx += " of " + config.Thousands(limit)
	}
	return ctx + riseText(r, used, limit)
}

// riseText is the rise ContextText says: ", rising 2,900 a minute, about
// 20m left", and "" where the rise is unread or nothing rises.
func riseText(r *ContextRise, used *int, limit int) string {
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
