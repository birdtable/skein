package pageframe

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const drawn = ` :● skein  v0.5
  Fleets  │  acme  2   shop  1  +2
╭─ Start ─────────────────────── 5 of 22 ─╮
│ Two agents are open, but every tool     │
│ call is refused.                        │
│                                         │
│▌› hub      asks: ship it?      31 min   │
│   Start one agent …                     │
╰─────────────────────────────────────────╯
  esc  fleets   ↵  start   $ skein fleet start
`

// A frame at another width, wrapped at another word, is the page's; one with
// another word, count, selection, row, key or command is not, and the first
// difference is named.
//
// What it costs when this fails: a screen drifts from the agreed page and every
// test is green, or a builder chases a difference nobody would see.
func TestDiffSeesWhatAPersonWould(t *testing.T) {
	t.Parallel()
	wide := strings.NewReplacer(
		"│ Two agents are open, but every tool     │\n│ call is refused.                        │", "│ Two agents are open, but       │\n│ every tool call is refused.    │",
		"hub      asks: ship it?      31 min", "hub   asks: ship it?   31 min",
		"─────────────────────── 5 of 22 ─╮", "──── 5 of 22 ─╮").Replace(drawn)
	if wide == drawn {
		t.Fatal("the frame at another width is the same frame")
	}
	if d := diff(drawn, wide); d != "" {
		t.Errorf("another width is a difference: %s", d)
	}
	for name, c := range map[string][3]string{
		"a word":          {"refused.", "held.", "is held."},
		"a count":         {"acme  2", "acme  3", "acme | 3"},
		"the title":       {"─ Start ─", "─ acme ─", "title: acme"},
		"the edge":        {"5 of 22", "4 of 22", "edge: 4 of 22"},
		"the selection":   {"▌› hub", "   hub", "row: hub"},
		"a row gone":      {"│   Start one agent …                     │\n", "", "keys:"},
		"a key":           {"↵  start", "↵  stop", "↵ | stop"},
		"the command":     {"$ skein fleet start", "$ skein fleet stop", "command: skein fleet stop"},
		"the Engine word": {"v0.5\n", "v0.5      ○ Engine down\n", "Engine down"},
	} {
		got := strings.Replace(drawn, c[0], c[1], 1)
		if d := diff(drawn, got); got == drawn || !strings.Contains(d, c[2]) {
			t.Errorf("%s: the difference is %q, without %q", name, d, c[2])
		}
	}
	if other := strings.Replace(drawn, "hub", "lead", 1); diff(drawn, other, "tabs", "keys") != "" || diff(drawn, other, "row") == "" {
		t.Error("a difference outside the parts asked for is told, or one inside is not")
	}
	if d := diff("one  two\nthree\n", "one    two\nfour\n"); !strings.Contains(d, "three") || !strings.Contains(d, "four") {
		t.Errorf("a typed frame's line is not compared: %q", d)
	}
}

// Every frame of the page has its text here, and either a golden that says the
// same or a line in waiting.txt, never both: the golden is held to the page
// here too, whether or not the test that draws it asked.
//
// What it costs when this fails: a screen of the agreed design is left out, or
// drawn another way, and nobody is told until the operator opens it.
func TestEveryFrameIsHeld(t *testing.T) {
	t.Parallel()
	golden := regexp.MustCompile(`^frame-(\d\.\d\w?)-80\.golden$`)
	built := map[string]string{}
	err := filepath.WalkDir(filepath.Join("..", ".."), func(at string, e fs.DirEntry, err error) error {
		if m := golden.FindStringSubmatch(e.Name()); err == nil && m != nil {
			built[m[1]] = at
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(filepath.Join("testdata", "waiting.txt"))
	if err != nil {
		t.Fatal(err)
	}
	waiting := strings.Fields(string(list))
	for _, id := range Frames() {
		at, ok := built[id]
		if waits := slices.Contains(waiting, id); ok && waits {
			t.Errorf("frame %s is drawn, in %s: take it out of waiting.txt", id, at)
		} else if !ok && !waits {
			t.Errorf("frame %s has no golden and waiting.txt does not name it", id)
		}
		if !ok {
			if _, err := pages.ReadFile("testdata/page/" + id + ".txt"); err != nil {
				t.Errorf("frame %s has no page file: %v", id, err)
			}
			continue
		}
		got, err := os.ReadFile(at) //nolint:gosec // a golden of this repo, found above
		if err != nil {
			t.Fatal(err)
		}
		Same(t, id, string(got))
		delete(built, id)
	}
	for id, at := range built {
		if !slices.Contains(Frames(), id) {
			t.Errorf("%s is a golden of frame %s, which the page does not have", at, id)
		}
	}
	for _, id := range waiting {
		if !slices.Contains(Frames(), id) {
			t.Errorf("waiting.txt names frame %s, which the page does not have", id)
		}
	}
}
