package words

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
)

// The fleet actions are the CLI's commands, by the verbs kernel/names maps to them,
// and a word that is not one is refused.
//
// What it costs when this fails: a form sends an action the CLI has no
// command for, or one renamed in names but not here.
func TestAnActionIsACommandsName(t *testing.T) {
	for _, a := range Actions {
		if names.Typed(strings.Fields(names.FromVerb(a.String()))) == "" {
			t.Errorf("%q is typed %q, which is not a command", a, names.FromVerb(a.String()))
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
