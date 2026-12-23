package tui

// The agents of one fleet that a start can act on, as the Start screen lists
// them: grouped, counted and matched.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Status is where one of a fleet's agents stands for a start.
type Status int

// The statuses. Unread is the zero value: an agent whose state was not read is
// never off (R5).
const (
	StatusUnread  Status = iota
	StatusRunning        // working, idle, waiting on you, starting or standing down
	StatusDown           // stopped unexpectedly
	StatusOff            // exited, done or never started
	StatusHeld           // a person's stop holds it down
	StatusQueued         // a guard or its lead holds its start back
)

// A Member is one of a fleet's declared agents as the Start screen reads it:
// who it reports to ("" at the top), where it stands, whether only a start or
// a note starts it, its newest call read, when skein last started it, and when
// one that is down or off came to be so, each nil where none was read.
type Member struct {
	Name, Lead string
	Status     Status
	OnDemand   bool
	Last       *time.Time
	Started    *time.Time
	Ended      *time.Time
}

// A Roster is one fleet's agents and its cap, read when the Start screen opens.
// Cap is 0 where it was not read. Read is whether the agents were read; Why
// is why not.
type Roster struct {
	Fleet   string
	Members []Member
	Cap     int
	Read    bool
	Why     string
}

// A RosterSource reads one fleet's roster. The command wires it; a test hands
// one in.
type RosterSource func(ctx context.Context, fleet string) Roster

// A group is one heading of the Start screen, in the order they are drawn.
type group int

// The groups, each an agent a start can act on, by why a person would pick it.
const (
	groupDown group = iota
	groupLeads
	groupOff
	groupOnDemand
	groupHeld
	groupQueued
	groupUnread
)

// heads is each group's heading.
var heads = [...]string{ //nolint:gochecknoglobals // the headings, read by startRows
	groupDown:     "Went down",
	groupLeads:    "Others wait for it",
	groupOff:      "Off, a note wakes them",
	groupOnDemand: "On demand, a note wakes them",
	groupHeld:     "Held by you",
	groupQueued:   "Queued",
	groupUnread:   "Unread",
}

// A candidate is a member a start can act on: its group, how many start with
// it, and the lead a queued member waits for, "" for none.
type candidate struct {
	Member
	group    group
	starts   int
	waitsFor string
}

// state is where c stands, in a word or two.
func (c candidate) state() string {
	switch {
	case c.Status == StatusDown:
		return wordDown
	case c.Status == StatusHeld:
		return "held by you"
	case c.Status == StatusQueued:
		return wordQueued
	case c.Status == StatusUnread:
		return wordUnread
	case c.OnDemand:
		return "on demand"
	}
	return wordOff
}

// words is what c's row says after its name: its state, and in a column of its
// own what is known beside it, at now. found is a row a filter found, which no
// heading stands over.
func (c candidate) words(now time.Time, found bool) (state, says string) {
	var parts []string
	switch {
	case c.Status == StatusDown:
		if c.Ended != nil {
			parts = append(parts, "exited "+clock(*c.Ended, now))
		}
		if !found {
			parts = append(parts, "not restarted")
		}
		says = strings.Join(parts, ", ")
	case c.waitsFor != "":
		says = "waits for " + c.waitsFor
	case c.Status == StatusOff && c.Ended != nil && c.starts == 0:
		says = "since " + clock(*c.Ended, now)
		if c.group == groupOff && !found {
			return says, "" // its heading says off
		}
	}
	if c.starts > 0 {
		starts := "starts " + strconv.Itoa(c.starts) + " with it"
		if says == "" {
			return c.state() + " · " + starts, ""
		}
		says += " · " + starts
	}
	return c.state(), says
}

// clock is t as a person at now reads it: the time, with its day where that is
// another.
func clock(t, now time.Time) string {
	t = t.Local()
	if y, m, d := now.Local().Date(); !now.IsZero() && (t.Year() != y || t.Month() != m || t.Day() != d) {
		return t.Format("2 Jan 15:04")
	}
	return t.Format("15:04")
}

// waits is whether m would start once its lead is at its prompt: off or
// queued, and not only on demand.
func waits(m Member) bool {
	return !m.OnDemand && (m.Status == StatusOff || m.Status == StatusQueued)
}

// waitingOn is the members below name that start once it is ready, through
// members that wait too, each lead before its own.
func (r Roster) waitingOn(name string) []string {
	seen := map[string]bool{name: true}
	var out []string
	var under func(lead string)
	under = func(lead string) {
		for _, m := range r.Members {
			if m.Lead == lead && waits(m) && !seen[m.Name] {
				seen[m.Name] = true
				out = append(out, m.Name)
				under(m.Name)
			}
		}
	}
	under(name)
	return out
}

// candidates is r's members a start can act on, in the screen's order: by
// group, then the roster's order. A lead's count is every member below it
// that waits for it, through members that wait too.
func (r Roster) candidates() []candidate {
	status := map[string]Status{}
	for _, m := range r.Members {
		status[m.Name] = m.Status
	}
	var out []candidate
	for _, m := range r.Members {
		if m.Status == StatusRunning {
			continue
		}
		c := candidate{Member: m, starts: len(r.waitingOn(m.Name))}
		if m.Status == StatusQueued && m.Lead != "" && status[m.Lead] != StatusRunning {
			if _, ok := status[m.Lead]; ok {
				c.waitsFor = m.Lead
			}
		}
		switch {
		case m.Status == StatusDown:
			c.group = groupDown
		case c.starts > 0:
			c.group = groupLeads
		case m.Status == StatusUnread:
			c.group = groupUnread
		case m.Status == StatusHeld:
			c.group = groupHeld
		case m.Status == StatusQueued:
			c.group = groupQueued
		case m.OnDemand:
			c.group = groupOnDemand
		default:
			c.group = groupOff
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b candidate) int { return int(a.group) - int(b.group) })
	return out
}

// running is how many of r's members run.
func (r Roster) running() int {
	n := 0
	for _, m := range r.Members {
		if m.Status == StatusRunning {
			n++
		}
	}
	return n
}

// room is the edge's words on the room left under the fleet's cap.
func (r Roster) room() string {
	run := r.running()
	switch free := r.Cap - run; {
	case r.Cap <= 0:
		return "room unread"
	case free <= 0:
		return "no room: " + strconv.Itoa(run) + " of " + strconv.Itoa(r.Cap) + " running"
	default:
		return "room for " + strconv.Itoa(free) + ": " + strconv.Itoa(run) + " of " + strconv.Itoa(r.Cap) + " running"
	}
}

// matching is cs whose name holds filter, any case, the closest first (the
// match nearest the name's start, then the shortest name) and the rest in
// their order. An empty filter is cs.
func matching(cs []candidate, filter string) []candidate {
	if filter == "" {
		return cs
	}
	f := strings.ToLower(filter)
	var out []candidate
	best, at := -1, 0
	for _, c := range cs {
		i := strings.Index(strings.ToLower(c.Name), f)
		if i < 0 {
			continue
		}
		if best < 0 || i < at || (i == at && len(c.Name) < len(out[best].Name)) {
			best, at = len(out), i
		}
		out = append(out, c)
	}
	if best > 0 {
		closest := out[best]
		out = append([]candidate{closest}, slices.Delete(out, best, best+1)...)
	}
	return out
}

// defaultPick is the row the Start screen opens on: the agent that went down
// with the newest call, else the one last started, else the first.
func defaultPick(cs []candidate) int {
	pick, down := 0, false
	var at time.Time
	for i, c := range cs {
		isDown := c.Status == StatusDown
		when := c.Started
		if isDown {
			when = c.Last
		}
		switch {
		case down && !isDown:
			continue
		case isDown && !down:
			pick, down, at = i, true, time.Time{}
			if when != nil {
				at = *when
			}
		case when != nil && when.After(at):
			pick, at = i, *when
		}
	}
	return pick
}
