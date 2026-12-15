// Package keys is the terminal app's one keymap: a table of keys by scope, read by
// Update to find what a key does, by the help overlay to list what a screen has, and
// by the tests that hold both. A screen names the scopes it takes; a key a scope lacks
// is no key of that screen, and never shows in its help.
//
// W20: both vim keys and arrows work, so movement is h j k l and the four arrows, and
// no action takes those letters. Park and job are the capitals K and J.
package keys

import "slices"

// A Scope is a set of keys a screen takes whole.
type Scope string

// The scopes. Every screen takes All; one with a selection takes Move as well, and one
// that lists agents takes Agents; the help overlay takes Help while it is open.
const (
	All    Scope = "all"
	Help   Scope = "help"
	Move   Scope = "move"
	Agents Scope = "agents"
	// Fleets is the Fleets screen's own keys: the one that opens the new-fleet screens.
	Fleets Scope = "fleets"
	// Wizard is the new-fleet screens' keys: next, back and the folder's edit.
	Wizard Scope = "wizard"
)

// An Action is what a key does.
type Action int

// The actions. None is the answer for a key no scope binds.
const (
	None Action = iota
	Quit
	ToggleHelp
	CloseHelp
	Left
	Down
	Up
	Right
	Park
	Job
	NewFleet
	Next
	Back
	Edit
)

// A Binding is one row of the table: the keys that do an action in a scope, and the
// words the help overlay shows for it. Foot puts it on the footer's line as well.
type Binding struct {
	Keys   []string // as bubbletea names a key press: "q", "ctrl+c", "left"
	Scope  Scope
	Action Action
	Help   string
	Foot   bool
}

// Table is every key of every screen, in the order the help overlay lists them.
func Table() []Binding {
	return []Binding{
		{Keys: []string{"q", "ctrl+c"}, Scope: All, Action: Quit, Help: "quit", Foot: true},
		{Keys: []string{"?"}, Scope: All, Action: ToggleHelp, Help: "help", Foot: true},
		{Keys: []string{"esc", "?"}, Scope: Help, Action: CloseHelp, Help: "close help"},
		{Keys: []string{"h", "left"}, Scope: Move, Action: Left, Help: "move left"},
		{Keys: []string{"j", "down"}, Scope: Move, Action: Down, Help: "move down"},
		{Keys: []string{"k", "up"}, Scope: Move, Action: Up, Help: "move up"},
		{Keys: []string{"l", "right"}, Scope: Move, Action: Right, Help: "move right"},
		{Keys: []string{"n"}, Scope: Fleets, Action: NewFleet, Help: "new fleet", Foot: true},
		{Keys: []string{"enter"}, Scope: Wizard, Action: Next, Help: "next", Foot: true},
		{Keys: []string{"esc"}, Scope: Wizard, Action: Back, Help: "back", Foot: true},
		{Keys: []string{"e"}, Scope: Wizard, Action: Edit, Help: "edit the folder"},
		{Keys: []string{"K"}, Scope: Agents, Action: Park, Help: "park"},
		{Keys: []string{"J"}, Scope: Agents, Action: Job, Help: "run a job"},
	}
}

// For is the bindings of scopes, in the table's order.
func For(scopes ...Scope) []Binding {
	var out []Binding
	for _, b := range Table() {
		if slices.Contains(scopes, b.Scope) {
			out = append(out, b)
		}
	}
	return out
}

// Lookup is what key does in scopes: the first binding of the table that names it in a
// scope given, or None.
func Lookup(key string, scopes ...Scope) Action {
	for _, b := range For(scopes...) {
		if slices.Contains(b.Keys, key) {
			return b.Action
		}
	}
	return None
}

// Dupes is each key bound twice in one scope, as "scope key". A key may serve two
// scopes a screen never takes together; one scope never binds it twice.
func Dupes(table []Binding) []string {
	seen := map[[2]string]bool{}
	var out []string
	for _, b := range table {
		for _, k := range b.Keys {
			id := [2]string{string(b.Scope), k}
			if seen[id] {
				out = append(out, string(b.Scope)+" "+k)
			}
			seen[id] = true
		}
	}
	return out
}

// A Selection is the cell a screen has on: a row and a column, which a movement
// action moves within the screen's rows and columns.
type Selection struct{ Row, Col int }

// Move is the selection after action a on rows by cols cells: one step, held inside the
// grid. Any other action leaves it where it is.
func (s Selection) Move(a Action, rows, cols int) Selection {
	switch a {
	case Left:
		s.Col--
	case Right:
		s.Col++
	case Up:
		s.Row--
	case Down:
		s.Row++
	case None, Quit, ToggleHelp, CloseHelp, Park, Job, NewFleet, Next, Back, Edit:
		return s
	}
	s.Row = min(max(s.Row, 0), max(rows-1, 0))
	s.Col = min(max(s.Col, 0), max(cols-1, 0))
	return s
}
