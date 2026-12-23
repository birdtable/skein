package words

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/names"
)

// An Action is one fleet action a form takes the way the terminal does,
// named by the CLI command that takes it. It is closed: the
// zero value is no action, and only the values below are any, so a form
// cannot send a free string as one.
type Action struct{ name string }

// The actions. They are named by the verb the record holds.
// ActApply is up, the reconcile.
//
//nolint:gochecknoglobals // a fixed list, which nothing writes
var (
	ActPlan    = Action{names.VerbPlan}
	ActApply   = Action{names.VerbUp}
	ActStart   = Action{names.VerbStart}
	ActStop    = Action{names.VerbStop}
	ActPark    = Action{names.VerbPark}
	ActRelease = Action{names.VerbRelease}
	ActSend    = Action{names.VerbSend}
	ActJob     = Action{names.VerbJob}
)

// Actions are all of them.
var Actions = []Action{ActPlan, ActApply, ActStart, ActStop, ActPark, ActRelease, ActSend, ActJob}

// String is the command's name, "" for no action.
func (a Action) String() string { return a.name }

// MarshalText is the command's name, and refuses no action.
func (a Action) MarshalText() ([]byte, error) {
	if a.name == "" {
		return nil, fmt.Errorf("no action")
	}
	return []byte(a.name), nil
}

// UnmarshalText reads a command's name, and refuses one that is not an
// action.
func (a *Action) UnmarshalText(b []byte) error {
	for _, x := range Actions {
		if x.name == string(b) {
			*a = x
			return nil
		}
	}
	return fmt.Errorf("%q is not a fleet action", b)
}
