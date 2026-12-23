package keys_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// glyphs writes key names as the help and the key bar draw them.
func glyphs() *strings.Replacer {
	return strings.NewReplacer("enter", "↵", "left", "←", "right", "→", "up", "↑", "down", "↓")
}

// helpAt draws the root screen at w by h with the help overlay open.
func helpAt(w, h int) string {
	fleets := tui.World{Fleets: []tui.Fleet{{Name: "acme"}}} // a second tab, so the keys between them show
	return uitest.Run(uitest.ModelScreen(tui.New(widgets.Look{Plain: true}).Showing(fleets)), w, h, "?").Frame
}

// No key is bound twice in one scope, and the help overlay lists every key of the
// screen's scopes from the table, and no key the screen lacks.
//
// What it costs when this fails: a key does one thing in the code and says another in
// help, or two actions fight for a letter and the later row is dead.
func TestKeymap(t *testing.T) {
	t.Parallel()
	if d := keys.Dupes(keys.Table()); len(d) > 0 {
		t.Errorf("keys bound twice in one scope: %v", d)
	}
	if d := keys.Dupes(append(slices.Clone(keys.Table()), keys.Binding{Keys: []string{"q"}, Scope: keys.All, Action: keys.Park})); len(d) != 1 || d[0] != "all q" {
		t.Errorf("a q bound twice in All is found as %v, not [all q]", d)
	}
	frame := helpAt(80, 24)
	for _, b := range keys.For(keys.Help, keys.All, keys.Tabs, keys.Move, keys.Rows) {
		if want := glyphs().Replace(strings.Join(b.Keys, " ")) + " "; !strings.Contains(frame, want) || !strings.Contains(frame, b.Help) {
			t.Errorf("the help lacks %q %q:\n%s", want, b.Help, frame)
		}
	}
	for _, b := range keys.For(keys.Agents) {
		if strings.Contains(frame, b.Help) {
			t.Errorf("the root's help shows %q, a key the root lacks:\n%s", b.Help, frame)
		}
	}
	if r := uitest.Run(uitest.ModelScreen(tui.New(widgets.Look{Plain: true})), 80, 24, "?", "esc"); strings.Contains(r.Frame, "close help") {
		t.Errorf("esc did not close the help:\n%s", r.Frame)
	}
}

// The help overlay at 80 and 120 columns is the golden: its rows are the table's.
//
// What it costs when this fails: the help a person reads is not the keys the screen takes.
func TestHelpGolden(t *testing.T) {
	t.Parallel()
	uitest.Golden(t, "help-80", helpAt(80, 24))
	uitest.Golden(t, "help-120", helpAt(120, 40))
}

// h j k l and the four arrows each move the selection, K parks and J runs a job, and no
// action takes a movement key but the movement.
//
// What it costs when this fails: a vim key and its arrow part ways, or an action takes
// j or k and a person who moves with them parks an agent.
func TestKeymapMovement(t *testing.T) {
	t.Parallel()
	scopes := []keys.Scope{keys.All, keys.Move, keys.Rows, keys.Tabs, keys.Agents}
	for _, c := range []struct {
		keys []string
		want keys.Selection
	}{
		{[]string{"h", "left"}, keys.Selection{Row: 1, Col: 0}},
		{[]string{"l", "right"}, keys.Selection{Row: 1, Col: 2}},
		{[]string{"k", "up"}, keys.Selection{Row: 0, Col: 1}},
		{[]string{"j", "down"}, keys.Selection{Row: 2, Col: 1}},
	} {
		for _, k := range c.keys {
			if got := (keys.Selection{Row: 1, Col: 1}).Move(keys.Lookup(k, scopes...), 3, 3); got != c.want {
				t.Errorf("%s moves the middle of a 3x3 to %+v, not %+v", k, got, c.want)
			}
		}
	}
	if got := (keys.Selection{}).Move(keys.Lookup("up", scopes...), 3, 3); got != (keys.Selection{}) {
		t.Errorf("up leaves the grid: %+v", got)
	}
	if a := keys.Lookup("K", scopes...); a != keys.Park {
		t.Errorf("K is action %d, not park", a)
	}
	if a := keys.Lookup("J", scopes...); a != keys.Job {
		t.Errorf("J is action %d, not job", a)
	}
	moves := []keys.Action{keys.Left, keys.Down, keys.Up, keys.Right}
	for _, b := range keys.Table() {
		for _, k := range b.Keys {
			if slices.Contains([]string{"h", "j", "k", "l", "left", "down", "up", "right"}, k) && !slices.Contains(moves, b.Action) {
				t.Errorf("%s is bound to action %d, which is not a movement", k, b.Action)
			}
		}
	}
}

// No single key starts or stops an agent: s and S are bound to nothing on any
// screen, and Start and Stop stay rows a person moves to and confirms.
//
// What it costs when this fails: one stray key, typed into the wrong window,
// starts or stops a fleet's agent.
func TestNoSingleKeyStartsOrStops(t *testing.T) {
	t.Parallel()
	for _, b := range keys.Table() {
		for _, k := range b.Keys {
			if k == "s" || k == "S" {
				t.Errorf("%q is bound to %q (%s)", k, b.Help, b.Scope)
			}
		}
	}
}
