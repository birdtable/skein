package tui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// Engine is the Engine as the brand line tells it.
type Engine int

// The Engine's states. Unread is the zero value: a reading that failed, or
// none yet, is never up (R5).
const (
	EngineUnread   Engine = iota
	EngineUp              // it answers
	EngineNeverRan        // no Engine has run here: a new Mac, quiet until it matters
	EngineDown            // it ran and does not answer
	EngineOther           // it answers as another release
)

// A World is what the app reads: this skein's version, the Engine, and
// every fleet skein knows. Counted is whether the fleets' counts were read
// at all; until then each fleet is "reading".
type World struct {
	Version string
	Engine  Engine
	// EngineWhy is what could not be read of the Engine, or the line that
	// fixes another release.
	EngineWhy string
	Fleets    []Fleet
	// Unread is the fleets skein knows, where they could not be read: never
	// an empty list that reads as none.
	Unread  string
	Counted bool
	// Needs is what needs a person across every fleet, oldest first, and At
	// when it was read, which each need's age is counted to.
	Needs []Need
	At    time.Time
}

// A Need is one thing waiting on a person: the fleet and agent it is in,
// why, and since when, nil where nothing said.
type Need struct {
	Fleet, Agent string
	Reason       string
	Since        *time.Time
}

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

// needLine is n as its row: who, in a column of width cells, why, in one of
// why cells, and how long it has waited.
func (w World) needLine(n Need, width, why int) string {
	who := n.Fleet + "/" + n.Agent
	if n.Agent == "" {
		who = n.Fleet
	}
	line := who + strings.Repeat(" ", max(width-len(who), 0)) + "   " + n.Reason
	if n.Since != nil && !w.At.IsZero() {
		line += strings.Repeat(" ", max(why-ansi.StringWidth(n.Reason), 0)) + "   " + age(w.At.Sub(*n.Since))
	}
	return line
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

// open is how many agents run across every fleet whose counts were read.
func (w World) open() int {
	n := 0
	for _, f := range w.Fleets {
		if f.Read {
			n += f.Running
		}
	}
	return n
}

// A Fleet is one fleet skein knows: its name, whether it is this folder's,
// its agents, and of them how many run and how many need a person. Read is
// whether the counts were read; Why is why not.
type Fleet struct {
	Name              string
	Dir               string // the folder its roster is in, as a person writes it (~ for the home)
	Here              bool
	Agents            int
	Names             []string // the agents it declares, as the filter finds them
	Running, NeedsYou int
	Down              int // stopped unexpectedly, never folded into off
	Read              bool
	Why               string
	// Warnings is the settings warnings the fleet's files carry, each named
	// so a line moving does not make it another. WarnWhy is why they could
	// not be read: unread, never none (R5).
	Warnings []string
	WarnWhy  string
}

// A Source reads the world: with counts false, the fleets and the Engine,
// at once; with counts true, what runs in each fleet as well, which takes
// longer. The command wires it; a test hands in a world.
type Source func(ctx context.Context, counts bool) World

// engineWord is the brand line's word on the Engine: "" while it is up or has
// never run, so a newcomer never meets the word until it matters.
func (w World) engineWord() string {
	switch w.Engine {
	case EngineUp, EngineNeverRan:
		return ""
	case EngineDown:
		return "Engine down"
	case EngineOther:
		return "Engine is another release: " + w.EngineWhy
	case EngineUnread:
	}
	if w.EngineWhy == "" {
		return "Engine unread"
	}
	return "Engine unread: " + w.EngineWhy
}

// reading is what a count says until it comes.
const reading = "reading…"

// fleetsTab is the first tab's name, and the Fleets screen's title.
const fleetsTab = "Fleets"

// tabs is the tab bar for the tab on: Fleets, then each fleet that is this
// folder's, the one on, or has something running or needing a person, with
// its count of what needs one; the rest fold to more.
func (w World) tabs(on string) ([]widgets.Tab, int) {
	out := []widgets.Tab{{Name: fleetsTab, On: on == fleetsTab}}
	more := 0
	for _, f := range w.Fleets {
		if !f.Here && f.Name != on && f.Running == 0 && f.NeedsYou == 0 {
			more++
			continue
		}
		out = append(out, widgets.Tab{Name: f.Name, Needs: f.NeedsYou, On: f.Name == on})
	}
	return out, more
}

// fleetLine is f as the Fleets screen's row: its name in a column of width
// cells, its agents, what runs, and whether it is this folder's.
func (w World) fleetLine(f Fleet, width int) string {
	agents := strconv.Itoa(f.Agents) + " agents"
	if f.Agents == 1 {
		agents = "1 agent"
	}
	line := f.Name + strings.Repeat(" ", max(width-len(f.Name), 0)) + "   " + agents + strings.Repeat(" ", max(10-len(agents), 0)) + "   " + w.running(f)
	if f.Here {
		line += "   ← this folder"
	}
	return line
}

// find is the fleet named name.
func (w World) find(name string) (Fleet, bool) {
	for _, f := range w.Fleets {
		if f.Name == name {
			return f, true
		}
	}
	return Fleet{}, false
}

// overview is f's own screen in words: what of it runs, and its folder.
func (w World) overview(f Fleet) []string {
	agents := strconv.Itoa(f.Agents) + " agents"
	if f.Agents == 1 {
		agents = "1 agent"
	}
	var says string
	switch {
	case !f.Read:
		says = f.Name + "'s " + agents + ": " + w.running(f) + "."
	case f.Running == 0 && f.NeedsYou == 0:
		says = "None of " + f.Name + "'s " + agents + " is running."
		if f.Agents == 1 {
			says = f.Name + "'s one agent is not running."
		}
	default:
		says = strconv.Itoa(f.Running) + " of " + f.Name + "'s " + agents + " are running"
		if f.Running == 1 {
			says = "1 of " + f.Name + "'s " + agents + " is running"
		}
		switch {
		case f.NeedsYou == 1:
			says += ", and 1 needs you"
		case f.NeedsYou > 1:
			says += ", and " + strconv.Itoa(f.NeedsYou) + " need you"
		}
		says += "."
	}
	return []string{says, f.Dir}
}

// running is what runs in f, in a person's words: nothing, a count and how
// many of it need a person, "reading" until the counts come, and unread with
// why where they could not be read.
func (w World) running(f Fleet) string {
	switch {
	case !f.Read && !w.Counted:
		return reading
	case !f.Read && f.Why != "":
		return "unread: " + f.Why
	case !f.Read:
		return "unread"
	case f.Running == 0 && f.NeedsYou == 0 && f.Down > 0:
		return "nothing running · " + strconv.Itoa(f.Down) + " down"
	case f.Running == 0 && f.NeedsYou == 0:
		return "nothing running"
	case w.Engine == EngineDown && f.Running > 0:
		return strconv.Itoa(f.Running) + " open, tool calls refused"
	}
	s := strconv.Itoa(f.Running) + " running"
	switch {
	case f.NeedsYou == 1:
		s += " (1 needs you)"
	case f.NeedsYou > 1:
		s += " (" + strconv.Itoa(f.NeedsYou) + " need you)"
	}
	if f.Down > 0 {
		s += " · " + strconv.Itoa(f.Down) + " down"
	}
	return s
}
