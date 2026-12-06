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

// The actions. ActApply is up, the reconcile that --apply once named.
var (
	ActPlan    = Action{names.Plan}
	ActApply   = Action{names.Up}
	ActStart   = Action{names.Start}
	ActStop    = Action{names.Stop}
	ActPark    = Action{names.Park}
	ActRelease = Action{names.Release}
	ActSend    = Action{names.Send}
	ActJob     = Action{names.Job}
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
