package read

// How status and the context warning say an agent's context: what it holds, of its
// limit, and how fast it rises (the transcript reader's spec.ContextRise).

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ContextText is how status says an agent's context of used tokens of
// limit, rising by r: "context 240,873 of 300,000, rising 2,900 a minute,
// about 20m left"; "context unread" where used is nil.
func ContextText(used *int, limit int, r *spec.ContextRise) string {
	ctx := "context unread"
	if used != nil {
		ctx = "context " + roster.Thousands(*used)
	}
	if limit > 0 {
		ctx += " of " + roster.Thousands(limit)
	}
	return ctx + riseText(r, used, limit)
}

// ContextLeft is the minutes left of limit at the rate r rises, whole
// minutes as the line says them, and false where the rate or the use is
// unread, nothing rises or the limit is already reached.
func ContextLeft(used *int, limit int, r *spec.ContextRise) (time.Duration, bool) {
	if r == nil || !r.Read || r.PerMinute <= 0 || used == nil || limit <= *used {
		return 0, false
	}
	return time.Duration((limit-*used)/r.PerMinute) * time.Minute, true
}

// riseText is the rise ContextText says: ", rising 2,900 a minute, about
// 20m left", and "" where the rise is unread or nothing rises.
func riseText(r *spec.ContextRise, used *int, limit int) string {
	if r == nil || !r.Read || r.PerMinute <= 0 {
		return ""
	}
	s := ", rising " + roster.Thousands(r.PerMinute) + " a minute"
	if left, ok := ContextLeft(used, limit, r); ok {
		m := int(left / time.Minute)
		left := fmt.Sprintf("%dm", m)
		if m >= 60 {
			left = fmt.Sprintf("%dh%02dm", m/60, m%60)
		}
		s += ", about " + left + " left"
	}
	return s
}
