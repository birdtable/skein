package contract

// Who holds a session: the live processes with its id, and the notes on a
// session more than the agent's own process holds.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/clock"
)

// A Holder is a live process that has a session's id, by the record Claude
// wrote for it: a second one is a hand-run `claude --resume` of a
// conversation another process appends to.
type Holder struct {
	PID int
	// Started is when the process began (the record's startedAt), zero where
	// the record does not say.
	Started time.Time
}

// Others are hs without the process pid: an agent's own. With no pid
// known (an agent whose SessionStart never bound one) a lone holder may be
// the agent itself, so none is another's; two are. A caller that knows the
// agent's own process is gone says so with ownGone, and every holder is
// another's.
func Others(hs []Holder, pid int, ownGone bool) []Holder {
	if pid <= 0 && !ownGone && len(hs) < 2 {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(hs), func(h Holder) bool { return h.PID == pid })
}

// Several is the note on a session more than one process holds, "session
// held by 2 processes: pids 41, 52", and "" for one or none.
func Several(hs []Holder) string {
	if len(hs) < 2 {
		return ""
	}
	pids := make([]string, len(hs))
	for i, h := range hs {
		pids[i] = fmt.Sprint(h.PID)
	}
	return fmt.Sprintf("session held by %d processes: pids %s", len(hs), strings.Join(pids, ", "))
}

// Outside is the note on a session held by a process beside the agent's own
// (own, the pid its binding names): "its session is also held by pid 52,
// since 07:08Z, a process skein did not bind to it". It says nothing where
// the agent's own process is not among the holders, since the agent is then
// down and the holder is the one that waits it out, and nothing
// where no other holds the session. With no own pid known it cannot say which
// is which, and says Several's count instead.
func Outside(hs []Holder, own int) string {
	if own <= 0 {
		return Several(hs)
	}
	if !slices.ContainsFunc(hs, func(h Holder) bool { return h.PID == own }) {
		return ""
	}
	others := Others(hs, own, false)
	if len(others) == 0 {
		return ""
	}
	parts := make([]string, len(others))
	for i, h := range others {
		parts[i] = fmt.Sprintf("pid %d", h.PID)
		if !h.Started.IsZero() {
			parts[i] += ", since " + clock.HM(h.Started)
		}
	}
	tail := ", a process skein did not bind to it"
	if len(others) > 1 {
		tail = ", processes skein did not bind to it"
	}
	return "its session is also held by " + strings.Join(parts, "; ") + tail
}
