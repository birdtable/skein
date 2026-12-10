package tui

import (
	"context"
	"strconv"
	"strings"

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
}

// A Fleet is one fleet skein knows: its name, whether it is this folder's,
// its agents, and of them how many run and how many need a person. Read is
// whether the counts were read; Why is why not.
type Fleet struct {
	Name              string
	Here              bool
	Agents            int
	Names             []string // the agents it declares, as the filter finds them
	Running, NeedsYou int
	Read              bool
	Why               string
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
	case f.Running == 0 && f.NeedsYou == 0:
		return "nothing running"
	}
	s := strconv.Itoa(f.Running) + " running"
	switch {
	case f.NeedsYou == 1:
		s += " (1 needs you)"
	case f.NeedsYou > 1:
		s += " (" + strconv.Itoa(f.NeedsYou) + " need you)"
	}
	return s
}
