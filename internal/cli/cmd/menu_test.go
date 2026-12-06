package cmd

import (
	"fmt"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/tooling/ask"
)

// #137: bare skein at a terminal offers the commands and returns the pick,
// with the agent it names picked from the roster and send's note asked for,
// so no row needs a second line typed. In an agent's session, as off a
// terminal, it asks nothing and the root prints the help.
//
// What it costs when this fails: a person picks start and is told to type
// the agent's name anyway; or an agent that runs skein bare hangs on a menu
// nobody will answer.
func TestTheMenuRunsThePickWithItsAgent(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	reply := map[string]string{"What would you like to do?": names.Start, "Which agent?": "builder"}
	person := &ask.Person{Yes: func(string) bool { return true }, Reply: func(title string) (string, bool) {
		v, ok := reply[title]
		return v, ok
	}}
	atTerminal(t, person)
	t.Setenv("SKEIN_AGENT", "")

	if argv, ok := Menu(p.file); !ok || !slices.Equal(argv, []string{names.Start, "builder"}) {
		t.Errorf("start: %v %v", argv, ok)
	}
	reply["What would you like to do?"], reply["The note"] = names.Send, "rebase on main"
	if argv, ok := Menu(p.file); !ok || !slices.Equal(argv, []string{names.Send, "builder", "rebase on main"}) {
		t.Errorf("send: %v %v", argv, ok)
	}
	reply["What would you like to do?"] = names.Status
	if argv, ok := Menu(p.file); !ok || !slices.Equal(argv, []string{names.Status}) {
		t.Errorf("status: %v %v", argv, ok)
	}
	reply["What would you like to do?"] = "quit" // the row's label: its value is never shown
	if argv, ok := Menu(p.file); ok {
		t.Errorf("quit ran %v", argv)
	}

	before := len(person.Asked())
	t.Setenv("SKEIN_AGENT", "builder")
	if argv, ok := Menu(p.file); ok || len(person.Asked()) != before {
		t.Errorf("in an agent's session: %v %v, asked %v", argv, ok, person.Asked()[before:])
	}
}
