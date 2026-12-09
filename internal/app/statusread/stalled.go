package statusread

// The heavy-job slots whose holder has stalled, as status says them: read
// by jobs.StalledRead and handed in, never judged again here (#396).

import (
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// StalledLines are status's lines for slots, each a stalled holder: its
// slot, who holds it and with what, how long its run has used no CPU time,
// in skein job's words, and how many wait behind it. Nothing is ended.
func StalledLines(slots []spec.StalledSlot) []string {
	out := make([]string, 0, len(slots))
	for _, s := range slots {
		out = append(out, fmt.Sprintf("%s slot %d, held by %s (%s): stalled %s, no CPU time since %s; %d waiting behind it; nothing was ended: it or its lead decides",
			s.Queue, s.Holder.Slot, s.Holder.Who(), s.Holder.Command, quietFor(s.Quiet), clock.HM(s.Holder.Progress), s.Waiting))
	}
	return out
}

// UnreadSlotLines are status's lines for slots whose holder, or the slots
// themselves (why), could not be read: unread, never stalled.
func UnreadSlotLines(slots []spec.UnreadSlot, why string) []string {
	var out []string
	if why != "" {
		out = append(out, "the job slots: "+why+", so whether a run stalls is unread")
	}
	for _, s := range slots {
		out = append(out, fmt.Sprintf("%s slot %d: %s, so whether its run stalls is unread", s.Queue, s.Slot, s.Why))
	}
	return out
}

// quietFor is a quiet run's length as skein job says it: 42m, 1h5m.
func quietFor(d time.Duration) string {
	return strings.TrimSuffix(d.Round(time.Minute).String(), "0s")
}
