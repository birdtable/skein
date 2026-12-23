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

// needLines is needs as rows: who, how long each has waited, and why, last,
// so only the reason is cut where a row does not fit.
func (w World) needLines(needs []Need, inFleet bool) []string {
	who, waited := 0, 0
	for _, n := range needs {
		who, waited = max(who, ansi.StringWidth(n.who(inFleet))), max(waited, ansi.StringWidth(w.waited(n)))
	}
	out := make([]string, 0, len(needs))
	for _, n := range needs {
		line := padTo(n.who(inFleet), who) + "   "
		if waited > 0 {
			line += padTo(w.waited(n), waited) + "   "
		}
		out = append(out, line+n.Reason)
	}
	return out
}

// padTo is s with blanks after it to width cells.
func padTo(s string, width int) string {
	return s + strings.Repeat(" ", max(width-ansi.StringWidth(s), 0))
}

// needsOf is what needs a person in fleet, oldest first.
func (w World) needsOf(fleet string) []Need {
	var out []Need
	for _, n := range w.Needs {
		if n.Fleet == fleet {
			out = append(out, n)
		}
	}
	return out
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
