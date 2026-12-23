package contract

// What needs a person, decided once: NeedFor for one agent, Tally for a
// fleet. The view and its --json, the morning report, and the app, fleet
// show and the agent tree each read them, so their counts agree.
// Here, so those packages read it without domain/state, which keeps these
// names for its callers.

import (
	"slices"
	"strconv"
	"strings"
)

// NeedTrust is the note on an agent held at the runtime's folder-trust question.
const NeedTrust = "trust this folder"

// AtDialog is the note on an agent whose pane runs and whose Claude has no
// session yet: it waits at a dialog before its first prompt.
const AtDialog = "its pane runs and Claude has no session yet: answer the dialog in its pane"

// A Need is something only a person can move: a question or dialog waiting
// on them, a stall, a start a guard holds at its limit, or the Engine down.
// An account's limit (it resets by itself), a start queued behind its lead,
// a paused or stopped agent, a crash and a state nobody could read are told
// where they are, never here.
type Need string

// The needs.
const (
	NeedPermission Need = "permission prompt"
	NeedQuestion   Need = "question"
	NeedLogin      Need = "trust or login"
	// NeedStandDown is a stand-down refused for unsaved work: the
	// person saves it or says to drop it.
	NeedStandDown Need = "refused stand-down"
	// NeedNotices is the project's notices to the operator not getting
	// through: no agent's, and the person fixes the channel.
	NeedNotices Need = "notices"
	// NeedStalled is a heavy-job slot held by a run that has used no CPU
	// time for its job's stall_after: the holder or its lead decides
	// whether to end it (#396).
	NeedStalled Need = "stalled"
	// NeedGuard is a start a guard holds at its limit that only a person
	// lifts: the cap, a team's share, a kind's max, the machine's cap,
	// memory, the disk or a failed setup step.
	NeedGuard Need = "guard at its limit"
	// NeedEngine is the Engine down: every tool call of the fleet is
	// refused until a person starts it. The fleet's, no agent's.
	NeedEngine Need = "engine down"
)

// PermissionWaits are waitingFor's values that ask for an approval
// (agent-view: "permission prompt for an approval ... sandbox request,
// worker request").
var PermissionWaits = []string{"permission prompt", "sandbox request", "worker request"} //nolint:gochecknoglobals // a table, read only

// PersonGuards are the start guards whose hold only a person lifts, by the
// guard's name (domain/guard's names). The phase is left out (a paused
// fleet is the person's choice, not a need), and so are the account (its
// window resets), the queue (behind another start or its lead) and the
// holder (a session resumed by hand ends by itself).
var PersonGuards = []string{"cap", "share", "kind", "machine", "memory", "disk", "setup"} //nolint:gochecknoglobals // a table, read only

// Seen is one agent as a surface read it, all NeedFor asks.
type Seen struct {
	State State
	// WaitingFor is the runtime's word for what a waiting agent waits on.
	WaitingFor string
	// Stalled is a heavy-job slot the agent holds with no CPU time for its
	// job's stall_after.
	Stalled bool
	// HeldBy is the name of the guard that holds a queued agent's start,
	// "" when none does or it was not read.
	HeldBy string
}

// NeedFor is what the agent needs of a person now, and false when it needs
// nothing a person can do. A wait comes first, then a stall, then a guard.
func NeedFor(a Seen) (Need, bool) {
	if a.State == WaitingOnYou {
		return waitNeed(a.WaitingFor), true
	}
	if a.Stalled {
		return NeedStalled, true
	}
	if a.State == Queued && slices.Contains(PersonGuards, a.HeldBy) {
		return NeedGuard, true
	}
	return "", false
}

func waitNeed(waitingFor string) Need {
	w := strings.ToLower(waitingFor)
	switch {
	case slices.Contains(PermissionWaits, w):
		return NeedPermission
	case strings.Contains(w, "trust") || strings.Contains(w, "login") || strings.Contains(w, "log in"):
		return NeedLogin
	}
	return NeedQuestion
}

// A Group is one of the four states a person sees. The eleven stay the
// record's and --json's words; a person reads these.
type Group string

// The four.
const (
	GroupRunning Group = "running"
	GroupQueued  Group = "queued"
	GroupOff     Group = "off"
	GroupDown    Group = "down"
)

// GroupOf is the state a person sees for s, and false for Unknown, which is
// none of the four: a session nobody could read is said as unread.
func GroupOf(s State) (Group, bool) {
	switch {
	case s.Running():
		return GroupRunning, true
	case s == Queued:
		return GroupQueued, true
	case s == StoppedUnexpectedly:
		return GroupDown, true
	case s == Held, s == Exited, s == Done, s == NotStarted:
		return GroupOff, true
	}
	return "", false
}

// A Count is a fleet's count line: each agent in one of the four groups,
// or Unread, and NeedsYou the agents NeedFor names plus the Engine when it
// is down. "6 running (2 need you) · 10 queued · 11 off · 1 down".
type Count struct {
	Running, Queued, Off, Down, Unread int
	NeedsYou                           int
}

// Tally counts agents for a fleet whose Engine is down or not.
func Tally(agents []Seen, engineDown bool) Count {
	var c Count
	for _, a := range agents {
		g, _ := GroupOf(a.State)
		switch g {
		case GroupRunning:
			c.Running++
		case GroupQueued:
			c.Queued++
		case GroupOff:
			c.Off++
		case GroupDown:
			c.Down++
		default:
			c.Unread++
		}
		if _, ok := NeedFor(a); ok {
			c.NeedsYou++
		}
	}
	if engineDown {
		c.NeedsYou++
	}
	return c
}

// Line is c in a person's words, a part at zero left out: "6 running (2 need
// you) · 10 queued · 11 off · 1 down". "nothing running" stands for none
// running where nothing needs a person and nothing is unread.
func (c Count) Line() string {
	s := strconv.Itoa(c.Running) + " running"
	switch {
	case c.Running == 0 && c.NeedsYou == 0 && c.Unread == 0:
		s = "nothing running"
	case c.NeedsYou == 1:
		s += " (1 needs you)"
	case c.NeedsYou > 1:
		s += " (" + strconv.Itoa(c.NeedsYou) + " need you)"
	}
	for _, part := range []struct {
		n    int
		word string
	}{{c.Queued, "queued"}, {c.Off, "off"}, {c.Down, "down"}, {c.Unread, "unread"}} {
		if part.n > 0 {
			s += " · " + strconv.Itoa(part.n) + " " + part.word
		}
	}
	return s
}
