package watch

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Deaf is an agent whose session has reported no change of the files skein
// has it watch since it started, while a note waits for it: its SessionStart
// answer, which names them, was lost, or the runtime watches none. Its lead
// is told once a start.
const Deaf = "takes no notes while it works"

// deafAfter is how long a note waits for a session that has reported
// nothing before it is found deaf: a hook that is well takes one in seconds,
// mid turn too.
const deafAfter = time.Minute

// deafFor is how long a start's rows stay open, the day of events a round
// reads, and deafWithin how old a start may be to be judged: less, so its
// first row is still among them.
const (
	deafFor    = 24 * time.Hour
	deafWithin = 23 * time.Hour
)

// deafFinding is the finding for a deaf session.
func deafFinding(a Agent, events []spec.SpoolEvent, now time.Time) []Finding {
	start, due := deafDue(a, events, now)
	if due.IsZero() || now.Before(due) {
		return nil
	}
	lead := a.Parent
	if lead == roster.Operator {
		lead = ""
	}
	what := "1 note waits"
	if a.Held > 1 {
		what = fmt.Sprintf("%d notes wait", a.Held)
	}
	return []Finding{{Agent: a.Name, Kind: Deaf, Since: start, Lead: lead, Operator: lead == "",
		Detail: fmt.Sprintf("%s, the oldest written %s, and its session has reported no note since it started %s. It gets them when its turn ends. If it sits idle with them unread, start it again: %s %s %s, then %s %s %s",
			what, a.HeldSince.UTC().Format("15:04Z"), start.UTC().Format("15:04Z"), names.Tool, names.Park, a.Name, names.Tool, names.Start, a.Name)}}
}

// deafDue is when a's session started and when it is found deaf, a minute
// after its oldest note could first reach it; zero where nothing waits, the
// session has reported a file since, or its events do not say.
func deafDue(a Agent, events []spec.SpoolEvent, now time.Time) (start, due time.Time) {
	if a.Session == "" || a.EventsUnread || a.Held == 0 || a.HeldSince.IsZero() || !a.State.Running() {
		return time.Time{}, time.Time{}
	}
	heard := false
	for e := range eventsOf(a, events).all() {
		switch {
		case e.Session != a.Session:
			continue
		case start.IsZero() || e.Kind == spec.SpoolSessionStart:
			start, heard = e.TS, false
		}
		heard = heard || e.Kind == spec.SpoolNative
	}
	if start.IsZero() || heard || now.Sub(start) >= deafWithin {
		return time.Time{}, time.Time{}
	}
	from := a.HeldSince
	if from.Before(start) {
		from = start
	}
	return start, from.Add(deafAfter)
}

// deafKept is whether key is a deaf start's told within deafFor: its rows
// stay open once its note is taken, so its next one tells no one again.
func deafKept(key string, now time.Time) bool {
	return toldWithin(key, Deaf, deafFor, now)
}
