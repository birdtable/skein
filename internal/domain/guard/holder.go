package guard

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/clock"
)

// Holder is the last check on a start: a start that resumes a session another
// live process holds is refused, since both append to one transcript. It
// reads the session records the planner read and starts nothing. It fails
// closed: records that could not be read refuse the start.
type Holder struct{}

// Name is "holder".
func (Holder) Name() string { return NameHolder }

// Check is the guard's answer for s. A fresh start mints its own session id
// and has nothing to share.
func (Holder) Check(_ context.Context, s contract.Start) contract.Verdict {
	switch {
	case !s.Resume || s.Session == "":
		return contract.Verdict{Reason: "no session to resume"}
	case s.HoldersUnread != "":
		return unreadV("who holds session %s: %s", short(s.Session), s.HoldersUnread)
	case len(s.Holders) == 0:
		return contract.Verdict{Reason: "no other process holds session " + short(s.Session)}
	}
	parts := make([]string, len(s.Holders))
	for i, h := range s.Holders {
		parts[i] = fmt.Sprintf("pid %d", h.PID)
		if !h.Started.IsZero() {
			parts[i] += " (started " + clock.HM(h.Started) + ")"
		}
	}
	return contract.Verdict{Refused: true, Reason: fmt.Sprintf("held: session %s is already held by %s, resumed by hand outside skein: a second process would append to the same transcript, so %s's notes are held until that process ends, and skein then delivers them and resumes its conversation", short(s.Session), strings.Join(parts, ", "), s.Agent)}
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
