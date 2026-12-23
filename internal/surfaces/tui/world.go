package tui

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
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
// every fleet skein knows. Counted is whether the fleets' counts have come
// back, read or not: until then each fleet is "reading", and after it one not
// Read is unread. It never says by itself that nothing needs a person.
type World struct {
	Version string
	Engine  Engine
	// EngineWhy is what could not be read of the Engine, or the command that
	// fixes one that is down or another version.
	EngineWhy string
	// EngineEnded is how the Engine that is down stopped, a sentence, "" where
	// none is known, and EngineDownAt when: zero where that was not said.
	EngineEnded  string
	EngineDownAt time.Time
	EngineRested bool // it stopped by itself, with nothing to do
	Fleets       []Fleet
	// Unread is why the fleets skein knows could not be read, the cause alone:
	// never an empty list that reads as none.
	Unread  string
	Counted bool
	// Needs is what needs a person across every fleet, oldest first, and At
	// when it was read, which each need's age is counted to.
	Needs []Need
	At    time.Time
	// Computer is what Fleets says of the machine in one row.
	Computer Computer
}

// unreadWords is why the fleets could not be read and what to do about it: the
// cause first, the Engine's in a person's words.
func (w World) unreadWords() []string {
	cause, fix := w.Unread, ""
	switch w.Engine {
	case EngineOther:
		cause, fix = "the Engine runs another version of skein.", w.EngineWhy
	case EngineDown:
		cause, fix = "the Engine isn't running.", w.EngineWhy
	case EngineUnread, EngineUp, EngineNeverRan:
	}
	out := []string{"Couldn't read your fleets: " + cause}
	if fix != "" {
		return append(out, "Run "+fix+". This screen then fills in by itself.")
	}
	return append(out, "This screen tries again by itself. If it stays like this, run skein doctor.")
}

// inOrder is the fleets as the app lists them: this folder's, those with
// something running or needing a person, then the rest, each in the order
// they came.
func inOrder(fleets []Fleet) []Fleet {
	rank := func(f Fleet) int {
		switch {
		case f.Here:
			return 0
		case f.Running > 0 || f.NeedsYou > 0:
			return 1
		}
		return 2
	}
	out := slices.Clone(fleets)
	slices.SortStableFunc(out, func(a, b Fleet) int { return rank(a) - rank(b) })
	return out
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
// whether the counts were read; Why is why not, short and with no folder in it,
// for a row, and Detail the same in full, for the fleet's own screen, where
// there is more to say.
type Fleet struct {
	Name              string
	Dir               string // the folder its roster is in, as a person writes it (~ for the home)
	File              string // its roster, whose warnings are read; "" where it did not open
	Here              bool
	Agents            int
	Names             []string // the agents it declares, as the filter finds them
	Running, NeedsYou int
	Queued, Off       int // waiting to start; stopped, held or never started
	Blocked           int // of Queued, those a person must unblock: listed with the needs
	Down              int // stopped unexpectedly, never folded into off
	// OnlyPaused is how many of Off are paused, where a start of the fleet
	// would start no agent: 0 where it would start one.
	OnlyPaused int
	// Keeps is whether skein starts its queued agents by itself, and Ends how
	// many times what starts them ended before skein stopped.
	Keeps       Keeps
	Ends        int
	StoppedAt   time.Time // when that was, zero where it was not said
	Held        []string  // the notes that wait for its agents, each with who for, where none runs
	DownNames   []string  // the Down agents, in the roster's order
	DownAt      time.Time // when the one Down agent ended, zero where that was not read, or more are down
	Waits       []LeadOff // of Queued, those behind a lead only a person starts
	Unread      int       // whose state was not read, never folded into off (R5)
	Read        bool
	Why, Detail string
	Log         bool // it keeps a run log
	// Members is every agent it declares, from the reading its counts are of, so
	// that the tree and the counts say the same; nil where that reading had none.
	Members []Member
	// Runs is each of the Running agents, in the roster's order.
	Runs []AtWork
	// Warnings is the settings warnings the fleet's files carry, each named
	// so a line moving does not make it another. WarnWhy is why they could
	// not be read: unread, never none (R5).
	Warnings []string
	WarnWhy  string
	Settings SettingsRead // those files as read, each warning whole
	// Forge is that the forge refuses skein for now, until when, and how many
	// of the fleet's run-log lines wait on this machine for it; "" where none does.
	Forge string
}

// A LeadOff is a lead a person put away, how, and how many queued agents wait
// for it.
type LeadOff struct {
	Lead, How string
	N         int
}

// An AtWork is one agent that runs: its state in the words status uses, and since
// when, nil where nothing said.
type AtWork struct {
	Agent, State string
	Since        *time.Time
}

// Keeps is whether skein starts a fleet's queued agents by itself.
type Keeps int

// Unread is the zero value: a reading that failed is never yes (R5).
const (
	KeepsUnread  Keeps = iota
	KeepsYes           // it starts them as room and their leads allow
	KeepsNot           // the fleet was never handed to the Engine
	KeepsStopped       // it ended too often, and skein starts none
)

// A Source reads the world: with counts false, the fleets and the Engine,
// at once; with counts true, what runs in each fleet as well, which takes
// longer. The command wires it; a test hands in a world.
type Source func(ctx context.Context, counts bool) World

// engineWord is the brand line's word on the Engine: "" while it is up, at rest
// or has never run, so a newcomer never meets the word until it matters.
func (w World) engineWord() string {
	switch w.Engine {
	case EngineUp, EngineNeverRan:
		return ""
	case EngineDown:
		if w.atRest() || w.counting() {
			return ""
		}
		return "Engine down"
	case EngineOther:
		return "Engine: another version"
	case EngineUnread:
	}
	if w.EngineWhy == "" {
		return "Engine unread"
	}
	return "Engine unread: " + w.EngineWhy
}

// fleetsTab is the first tab's name, and the Fleets screen's title.
const fleetsTab = "Fleets"

// tabs is the tab bar for the tab on: Fleets, then this folder's fleet, the
// one on and each that runs an agent or needs a person, with its count of what
// does, in the order Fleets lists them, and how many fleets are left out.
func (w World) tabs(on string) (tabs []widgets.Tab, more int) {
	tabs = []widgets.Tab{{Name: fleetsTab, On: on == fleetsTab}}
	for _, f := range w.Fleets {
		if f.Here || f.Name == on || f.NeedsYou > 0 || f.Running > 0 {
			tabs = append(tabs, widgets.Tab{Name: f.Name, Needs: f.NeedsYou, On: f.Name == on})
		} else {
			more++
		}
	}
	return tabs, more
}

// fleetLine is f as the Fleets screen's row: its name in a column of width
// cells, its agents, what runs, and whether it is this folder's. A fleet whose
// roster was not read names no agents: nobody counted them (R5).
func (w World) fleetLine(f Fleet, width int) string {
	agents := strconv.Itoa(f.Agents) + " agents"
	if f.Agents == 1 {
		agents = "1 agent"
	}
	line := padTo(f.Name, width) + "   "
	if f.Agents > 0 || f.Why == "" {
		line += padTo(agents, 10) + "   "
	}
	line += w.glance(f)
	if f.Here {
		line += "   ← this folder"
	}
	return line
}

// glance is what runs in f for a list of fleets, which leaves out what waits and
// what is off: its own screen says those.
func (w World) glance(f Fleet) string {
	f.Queued, f.Off = 0, 0
	return w.running(f)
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

// overview is what f's own screen says beside the count on its edge: why f is
// unread, or that it has no agents, and "" where the edge says it all.
func (w World) overview(f Fleet) string {
	switch {
	case !f.Read && f.Why != "":
		return "Couldn't read what runs in " + f.Name + ": " + cmp.Or(f.Detail, f.Why)
	case !f.Read && !w.Counted:
		return ""
	case !f.Read:
		return "Couldn't read what runs in " + f.Name + "."
	case f.Unread > 0:
		return "Couldn't read what " + strconv.Itoa(f.Unread) + " of its " + strconv.Itoa(f.Agents) + " agents do."
	case f.Agents == 0:
		return "It has no agents yet."
	}
	return ""
}

// edge is the count on the top edge of f's own screen: the word alone where f
// is unread, whose reason the screen itself says.
func (w World) edge(f Fleet) string {
	if !f.Read && (w.Counted || f.Why != "") {
		return wordUnread
	}
	return w.running(f)
}

// running is what runs in f, in a person's words: nothing, a count and how
// many of it need a person, then those queued, off, down and unread, each left
// out at zero: "6 running (2 need you) · 10 queued · 11 off · 1 down". It is
// "reading" until the counts come, and unread with why where they could not be
// read. "nothing running" is said only where none is unread.
func (w World) running(f Fleet) string {
	switch {
	case !f.Read && f.Why != "":
		return "unread: " + f.Why
	case !f.Read && !w.Counted:
		return wordReading
	case !f.Read:
		return wordUnread
	}
	return w.countLine(f.count())
}

// count is f's agents, each in one group.
func (f Fleet) count() contract.Count {
	return contract.Count{Running: f.Running, Queued: f.Queued, Off: f.Off, Down: f.Down, Unread: f.Unread, NeedsYou: f.NeedsYou}
}

// countLine is c in words, those that run only open while the Engine is down.
func (w World) countLine(c contract.Count) string {
	s := c.Line()
	if w.Engine == EngineDown && c.Running > 0 {
		n := strconv.Itoa(c.Running)
		s = n + " open, tool calls refused" + strings.TrimPrefix(s, n+" running")
	}
	return s
}

// total is the count line of every fleet's agents together, for a screen that
// is no one fleet's: "" with no fleet, and the fleets not read counted apart,
// so nothing is said to run only where all were read (R5).
func (w World) total() string {
	var c contract.Count
	missed := 0
	for _, f := range w.Fleets {
		if !f.Read {
			missed++
			continue
		}
		n := f.count()
		c.Running, c.Queued, c.Off = c.Running+n.Running, c.Queued+n.Queued, c.Off+n.Off
		c.Down, c.Unread, c.NeedsYou = c.Down+n.Down, c.Unread+n.Unread, c.NeedsYou+n.NeedsYou
	}
	if read := len(w.Fleets) - missed; w.Engine == EngineDown && c.NeedsYou >= read && read > 0 {
		c.NeedsYou -= read - 1 // each fleet counts the one Engine that is down
	}
	switch {
	case w.Unread != "":
		return wordUnread
	case len(w.Fleets) == 0:
		return ""
	case missed > 0 && !w.Counted:
		return wordReading
	case missed == len(w.Fleets):
		return wordUnread
	case missed == 0:
		return w.countLine(c)
	}
	s := w.countLine(c)
	if rest, ok := strings.CutPrefix(s, "nothing running"); ok {
		s = "0 running" + rest
	}
	return s + " · " + strconv.Itoa(missed) + " " + plural(missed, "fleet") + " unread"
}
