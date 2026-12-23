package words

import (
	"fmt"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// FullLimit is a counted limit a start meets full, as a person reads it: which
// guard, of is what it counts (the fleet at its cap, the team, the kind, ""
// for this computer), and its count. Kept is the places this computer keeps
// for other fleets.
type FullLimit struct {
	Guard, Of       string
	Used, Max, Kept int
}

// String is l as a clause with no full stop: "acme's share of this computer is
// 6 agents, and 6 are running".
func (l FullLimit) String() string {
	most, are := fmt.Sprintf("%d agents", l.Max), fmt.Sprintf(", and %d are running", l.Used)
	if l.Max == 1 {
		most = "1 agent"
	}
	if l.Used == 1 {
		are = ", and 1 is running"
	}
	switch {
	case l.Guard == spec.GuardShare:
		return "team " + l.Of + "'s share is " + most + are
	case l.Guard == spec.GuardKind:
		return "at most " + strconv.Itoa(l.Max) + " of kind " + l.Of + " run at once" + are
	case l.Guard == spec.GuardMachine && l.Used < l.Max:
		return fmt.Sprintf("this computer keeps %d of its %d places for other fleets, and the other %d are taken", l.Kept, l.Max, l.Max-l.Kept)
	case l.Guard == spec.GuardMachine:
		return "this computer runs " + most + " at most" + are
	}
	return l.Of + "'s share of this computer is " + most + are
}
