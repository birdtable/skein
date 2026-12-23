package lifecycle

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// RunningHeld is what status says first for an agent that runs while notes
// wait in its inbox: "running, 2 notes held for 25m", by the oldest, with
// what to do once that one has waited a minute (missed).
// A running agent's hook takes its notes, so one that holds them is not
// down: its hook missed the change. "" for nothing held, and for an
// inbox that cannot be listed or read, which HeldFor says itself.
func RunningHeld(dirs paths.Dirs, project, agent string, now time.Time) string {
	in, err := spec.WiredInbox()
	if err != nil {
		return ""
	}
	l, ok := in.(spec.InboxLister)
	if !ok {
		return ""
	}
	notes, err := l.Waiting(dirs.State, project, agent)
	if err != nil || len(notes) == 0 {
		return ""
	}
	oldest := notes[0].At
	for _, n := range notes[1:] {
		if n.At.Before(oldest) {
			oldest = n.At
		}
	}
	what := "1 note"
	if len(notes) > 1 {
		what = fmt.Sprintf("%d notes", len(notes))
	}
	held := fmt.Sprintf("running, %s held for %s", what, age(now.Sub(oldest)))
	if now.Sub(oldest) < missedAfter {
		return held
	}
	return held + missed
}

// missedAfter is how long a running agent holds a note before its status
// says its hook has not taken it: one that is well takes it in seconds.
const missedAfter = time.Minute

// missed is what status adds then, and what to do. It holds no "; ", which
// parts an agent's note (WithoutHeld).
const missed = ": not yet taken by its hook. Unless a focus holds it back, that happens when its turn ends, and if it sits idle, pause it and start it"

// runningHeld is a RunningHeld, whole.
var runningHeld = regexp.MustCompile(`^running, \d+ notes? held for `)

// WithRunningHeld is note with RunningHeld added, for an agent that runs;
// note as it is for one that does not, or that holds nothing.
func WithRunningHeld(dirs paths.Dirs, note, project, agent string, running bool, now time.Time) string {
	if !running {
		return note
	}
	if h := RunningHeld(dirs, project, agent, now); h != "" {
		return strings.TrimPrefix(note+"; "+h, "; ")
	}
	return note
}
