package tui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// A Need is one thing waiting on a person: the fleet and agent it is in,
// why, and since when, nil where nothing said.
type Need struct {
	Fleet, Agent string
	Reason       string
	Since        *time.Time
	// Verb is what ↵ does about it on its fleet's overview, "" for nothing.
	Verb string
}

// What ↵ does about a need: go into the agent's session, to answer what it
// asks there or to talk to it, open the Start screen on it, or open the
// agent's own screen, where a stalled one is nudged.
const (
	VerbAnswer = "answer"
	VerbTalk   = "talk"
	VerbStart  = "start …"
	VerbOpen   = wordOpen
)

// SortNeeds puts needs oldest first, those with no time last, in the order
// they came.
func SortNeeds(needs []Need) {
	slices.SortStableFunc(needs, func(a, b Need) int {
		switch {
		case a.Since == nil && b.Since == nil:
			return 0
		case a.Since == nil:
			return 1
		case b.Since == nil:
			return -1
		}
		return a.Since.Compare(*b.Since)
	})
}

// who is what n is about: its agent, after its fleet unless the screen is
// that fleet's own.
func (n Need) who(inFleet bool) string {
	switch {
	case n.Agent == "":
		return n.Fleet
	case inFleet:
		return n.Agent
	}
	return n.Fleet + "/" + n.Agent
}

// waited is how long n has waited, "" where nothing said.
func (w World) waited(n Need) string {
	if n.Since == nil || w.At.IsZero() {
		return ""
	}
	return age(w.At.Sub(*n.Since))
}

// needLines is needs as rows of width cells: who, why, and how long each has
// waited, last, unless its reason says that. Only the reason is cut where a row
// does not fit.
func (w World) needLines(needs []Need, inFleet bool, width int) []string {
	return w.needLinesAt(needs, inFleet, width, 0)
}

// needLinesAt is needLines with the reasons starting past who cells of name, or
// past the longest name.
func (w World) needLinesAt(needs []Need, inFleet bool, width, who int) []string {
	const gap = "   "
	why, waited := 0, 0
	for _, n := range needs {
		who, why = max(who, ansi.StringWidth(n.who(inFleet))), max(why, ansi.StringWidth(n.says(inFleet)))
		waited = max(waited, ansi.StringWidth(w.waitedApart(n)))
	}
	room := width - who - len(gap)
	if waited > 0 {
		room -= waited + len(gap)
	}
	why = max(min(why, room), 1)
	out := make([]string, 0, len(needs))
	for _, n := range needs {
		line := padTo(n.who(inFleet), who) + gap + padTo(ansi.Truncate(n.says(inFleet), why, "…"), why) + gap + w.waitedApart(n)
		out = append(out, strings.TrimRight(line, " "))
	}
	return out
}

// says is why n needs a person: on its fleet's own overview, of an agent whose
// screen ↵ opens, what can be done there too.
func (n Need) says(inFleet bool) string {
	if inFleet && n.Verb == VerbOpen {
		return n.Reason + " · nudge or look"
	}
	return n.Reason
}

// waitedApart is how long n has waited, "" where its reason says so itself.
func (w World) waitedApart(n Need) string {
	if s := w.waited(n); !strings.Contains(n.Reason, s) {
		return s
	}
	return ""
}

// padTo is s with blanks after it to width cells.
func padTo(s string, width int) string {
	return s + strings.Repeat(" ", max(width-ansi.StringWidth(s), 0))
}

// needsOf is what needs a person in fleet, oldest first: those of agents that
// don't run before those of agents that do, which its overview lists with the
// rest that run.
func (w World) needsOf(fleet string) []Need {
	down, running := w.needsApart(fleet)
	return append(down, running...)
}

// needsApart is needsOf in its two parts.
func (w World) needsApart(fleet string) (down, running []Need) {
	f, _ := w.find(fleet)
	for _, n := range w.Needs {
		if n.Fleet != fleet {
			continue
		}
		if slices.ContainsFunc(f.Runs, func(r AtWork) bool { return r.Agent == n.Agent }) {
			running = append(running, n)
		} else {
			down = append(down, n)
		}
	}
	return down, running
}

// noNeed is said only where everything was read (noNeeds).
const noNeed = "Nothing needs you."

// noNeeds is what Fleets says where it lists no need: that nothing needs you
// only where every agent of every fleet was read, and what was not read
// otherwise (R5).
func (w World) noNeeds() string {
	read, unread := 0, 0
	for _, f := range w.Fleets {
		unread += f.Unread
		if f.Read {
			read++
		}
	}
	switch {
	case w.Unread != "", read == 0 && len(w.Fleets) > 0:
		return "Can't tell what needs you: the fleets weren't read."
	case unread > 0:
		return "Nothing needs you among the agents that were read."
	case read < len(w.Fleets):
		return "Nothing needs you in the fleets that were read."
	}
	return noNeed
}

// age is d as a person says how long something waited.
func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + " min"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + " d"
}
