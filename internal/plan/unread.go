package plan

// What a stand-down asked of an agent that still runs reads as, while its
// hook has not read it: status, send, doctor and the view say it in these
// words, from here.

import (
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
)

// UnreadWords is what is said of name's stand-down, asked at asked and
// unread at now: its age, and how the roster's standdown_unread_after lets
// a park close it. A request with no time on it is unread, never old.
func UnreadWords(f *formation.Formation, name string, asked, now time.Time) string {
	park := names.Expand(names.Tool + " {park} " + name + "")
	if asked.IsZero() {
		return "stand-down asked at a time not recorded, unread by the hook; " + park + " is refused until it is read, since its age is not known"
	}
	age := now.Sub(asked).Round(time.Minute)
	words := "stand-down asked " + age.String() + " ago, unread by the hook"
	limit, ok := f.StandDownUnreadLimit()
	switch {
	case !ok:
		return words + "; standdown_unread_after is never, so only its hook reading it ends it"
	case now.Sub(asked) >= limit:
		return words + ", past standdown_unread_after (" + limit.String() + "): " + park + " closes it at its prompt"
	}
	return words + "; " + park + " closes it at its prompt once it is " + limit.String() + " old (standdown_unread_after)"
}

// UnreadIn is UnreadWords for name in w, "" unless an idle stand-down
// holds it and the launcher still holds its session, unsettled.
func UnreadIn(f *formation.Formation, w World, name string, now time.Time) string {
	o := w.Observed[name]
	for _, a := range w.Agents {
		if a.Name == name && a.Asleep && o.Held && !o.Settled {
			return UnreadWords(f, name, a.AsleepAt, now)
		}
	}
	return ""
}

// UnreadAfter is UnreadIn after "; ", for the end of a sentence, and ""
// where there is nothing to say.
func UnreadAfter(f *formation.Formation, w World, name string, now time.Time) string {
	if s := UnreadIn(f, w, name, now); s != "" {
		return "; " + s
	}
	return ""
}

// UnreadAll is each such agent of w, in the roster's order, as
// "<name>: <words>": doctor's warnings.
func UnreadAll(f *formation.Formation, w World, now time.Time) []string {
	var out []string
	for _, a := range w.Agents {
		if s := UnreadIn(f, w, a.Name, now); s != "" {
			out = append(out, a.Name+": "+s)
		}
	}
	return out
}
