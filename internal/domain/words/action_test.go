package words

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
)

// The fleet actions are the CLI's commands, by the names kernel/names holds,
// and a word that is not one is refused.
//
// What it costs when this fails: a form sends an action the CLI has no
// command for, or one renamed in names but not here.
func TestAnActionIsACommandsName(t *testing.T) {
	var commands []string
	for _, k := range names.Keys() {
		commands = append(commands, names.Expand("{"+k+"}"))
	}
	for _, a := range Actions {
		if !slices.Contains(commands, a.String()) {
			t.Errorf("%q is not a command", a)
		}
		var back Action
		b, err := a.MarshalText()
		if err != nil || back.UnmarshalText(b) != nil || back != a {
			t.Errorf("%q does not read back: %v", a, err)
		}
	}
	var a Action
	if a.UnmarshalText([]byte("phase")) == nil {
		t.Error("phase read as an action")
	}
	if _, err := (Action{}).MarshalText(); err == nil {
		t.Error("no action was written as one")
	}
}
