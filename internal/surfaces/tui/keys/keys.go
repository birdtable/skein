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

// The scopes. Every screen takes All but one typed into, which takes Typing alone; one with rows to select takes Rows, and Move where ↵ opens one, and one
// that lists agents takes Agents; the help overlay takes Help while it is open.
const (
	All     Scope = "all"
	Help    Scope = "help"
	Move    Scope = "move"   // a screen whose selected row opens
	Rows    Scope = "rows"   // a screen with rows to select
	Tabs    Scope = "tabs"   // a screen under the tabs: ← and → move between them
	Fleet   Scope = "fleet"  // a screen Fleets opens: esc goes back to it
	Fleets  Scope = "fleets" // the Fleets screen alone: what it opens beside a fleet
	Makes   Scope = "makes"  // Fleets, where a new fleet can be made
	Steps   Scope = "steps"  // the new-fleet steps: on and back
	Folder  Scope = "folder" // the step whose folder can be edited
	Agents  Scope = "agents"
	Tree    Scope = "tree"    // one fleet's agents by who leads whom: ← and → fold and show a team
	Finds   Scope = "finds"   // a screen that opens the filter over every fleet's agents
	Typing  Scope = "typing"  // a filter while it is open, over every fleet or on the Start screen: text goes to it, so it takes no letter key
	Edits   Scope = "edits"   // a folder being edited: text goes to it, and it takes only keys that move and delete
	Chosen  Scope = "chosen"  // a start under way, or the Engine's stop: esc goes back to the screen it was asked from
	Chooses Scope = "chooses" // either of them while it has a row to choose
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
	Open    // the selected row's screen
	Back    // the screen above
	OpenMac // the This computer screen
	Find    // the filter over every fleet's agents
	CloseFind
	Backspace
	Home     // the start of the text being edited
	End      // its end
	Clear    // what is before its cursor, deleted
	NewFleet // the new-fleet steps
	Next     // the next step
	Edit     // the folder, edited
	NextField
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

// The keys bound in several scopes, as bubbletea names them, and the words two of
// them share.
const (
	enter = "enter"
	esc   = "esc"
	back  = "back"
	left  = "left"
	right = "right"
	ctrlC = "ctrl+c"
	quit  = "quit"
)

// Table is every key of every screen, in the order the help overlay lists them.
func Table() []Binding {
	return []Binding{
		{Keys: []string{"q", ctrlC}, Scope: All, Action: Quit, Help: quit, Foot: true},
		{Keys: []string{"?"}, Scope: All, Action: ToggleHelp, Help: "help"},
		{Keys: []string{enter}, Scope: Move, Action: Open, Help: "open"},
		{Keys: []string{"j", "down"}, Scope: Rows, Action: Down, Help: "move down"},
		{Keys: []string{"k", "up"}, Scope: Rows, Action: Up, Help: "move up"},
		{Keys: []string{"h", left}, Scope: Tabs, Action: Left, Help: "the tab before"},
		{Keys: []string{"l", right}, Scope: Tabs, Action: Right, Help: "the tab after"},
		{Keys: []string{esc}, Scope: Fleet, Action: Back, Help: "fleets"},
		{Keys: []string{"m"}, Scope: Fleets, Action: OpenMac, Help: "this computer"},
		{Keys: []string{"n"}, Scope: Makes, Action: NewFleet, Help: "new fleet"},
		{Keys: []string{enter}, Scope: Steps, Action: Next, Help: "next"},
		{Keys: []string{"e"}, Scope: Folder, Action: Edit, Help: "edit the field"},
		{Keys: []string{"tab"}, Scope: Folder, Action: NextField, Help: "next field"},
		{Keys: []string{esc}, Scope: Steps, Action: Back, Help: back},
		{Keys: []string{enter}, Scope: Edits, Action: Open, Help: "keep the folder"},
		{Keys: []string{esc}, Scope: Edits, Action: CloseFind, Help: "leave it as it was"},
		{Keys: []string{left}, Scope: Edits, Action: Left, Help: "a letter left"},
		{Keys: []string{right}, Scope: Edits, Action: Right, Help: "a letter right"},
		{Keys: []string{"home", "ctrl+a"}, Scope: Edits, Action: Home, Help: "the start"},
		{Keys: []string{"end", "ctrl+e"}, Scope: Edits, Action: End, Help: "the end"},
		{Keys: []string{"backspace"}, Scope: Edits, Action: Backspace, Help: "delete a letter"},
		{Keys: []string{"ctrl+u"}, Scope: Edits, Action: Clear, Help: "delete all before the cursor"},
		{Keys: []string{ctrlC}, Scope: Edits, Action: Quit, Help: quit},
		{Keys: []string{"h", left}, Scope: Tree, Action: Left, Help: "fold its team"},
		{Keys: []string{"l", right}, Scope: Tree, Action: Right, Help: "show its team"},
		{Keys: []string{esc}, Scope: Tree, Action: Back, Help: back},
		{Keys: []string{enter}, Scope: Chooses, Action: Open, Help: "do the selected row"},
		{Keys: []string{esc}, Scope: Chosen, Action: Back, Help: back},
		{Keys: []string{"/"}, Scope: Finds, Action: Find, Help: "find an agent"},
		{Keys: []string{enter}, Scope: Typing, Action: Open, Help: "open"},
		{Keys: []string{esc}, Scope: Typing, Action: CloseFind, Help: back},
		{Keys: []string{"down", "ctrl+n"}, Scope: Typing, Action: Down, Help: "next agent"},
		{Keys: []string{"up", "ctrl+p"}, Scope: Typing, Action: Up, Help: "previous agent"},
		{Keys: []string{"backspace"}, Scope: Typing, Action: Backspace, Help: "delete a letter"},
		{Keys: []string{"ctrl+u"}, Scope: Typing, Action: Clear, Help: "delete all"},
		{Keys: []string{ctrlC}, Scope: Typing, Action: Quit, Help: quit},
		{Keys: []string{"K"}, Scope: Agents, Action: Park, Help: "pause"},
		{Keys: []string{"J"}, Scope: Agents, Action: Job, Help: "run a job"},
		// last, after the keys of the screen the help is opened on; ? closes it
		// too, since it opens and closes it
		{Keys: []string{esc}, Scope: Help, Action: CloseHelp, Help: "close help"},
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
	case None, Quit, ToggleHelp, CloseHelp, Park, Job, Open, Back, OpenMac, Find, CloseFind, Backspace, NewFleet, Next, Edit, Home, End, Clear:
		return s
	}
	s.Row = min(max(s.Row, 0), max(rows-1, 0))
	s.Col = min(max(s.Col, 0), max(cols-1, 0))
	return s
}
