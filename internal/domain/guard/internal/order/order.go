// Package order holds the order the tool-call guards run in (9.2): a table
// of six slots and the runner that follows it. It decides nothing itself:
// each slot's guard decides, and the runner asks them in the table's
// order, skipping an empty slot, until one stops the call.
package order

// A Verdict is one guard's answer on a call: Stop ends the run there, the
// call held or decided, and Reason says why.
type Verdict struct {
	Stop   bool
	Reason string
}

// A Guard decides on a call of type C.
type Guard[C any] interface {
	Check(call C) Verdict
}

// A Step is one slot the runner asked: its name and the guard's verdict.
type Step struct {
	Slot    string
	Verdict Verdict
}

// Run asks each filled slot's guard about call, in the table's order, and
// stops at the first that stops the call. Its steps are the slots it
// asked, in order; the verdict is the one that stopped the call, or the
// zero Verdict when none did.
func (s Slots[C]) Run(call C) (Verdict, []Step) {
	var steps []Step
	for _, name := range slots {
		g := s.guard(name)
		if g == nil {
			continue
		}
		v := g.Check(call)
		steps = append(steps, Step{Slot: name, Verdict: v})
		if v.Stop {
			return v, steps
		}
	}
	return Verdict{}, steps
}
