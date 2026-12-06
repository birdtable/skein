package runtimetest

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A RungFixture reads one status through the adapter's own code and says
// which rung of the ladder the reading came from: the hook
// events, the runtime's stream or list, or the process table. It returns an
// error where the reading could not be made, and an unread reading is never
// a rung (R5).
type RungFixture func() (spec.StatusRung, error)

// ladderFaults is what the case's status claim does not keep: a status
// declared on or partial with no fixture that reads one, a fixture that
// fails, and a declared rung above the highest one a fixture produced. A
// status declared off claims no rung and needs no fixture.
func (c CapsCase) ladderFaults() []string {
	e, ok := c.Declared[spec.CapStatus]
	if !ok || e.State == spec.CapOff || e.Rung.Rank() < 0 {
		return nil
	}
	if len(c.Ladder) == 0 {
		return []string{fmt.Sprintf("%s: status claims the %s rung and no ladder fixture reads a status: add one, or declare the rung a fixture shows", c.Runtime, e.Rung)}
	}
	var out []string
	best := spec.RungNone
	for _, fix := range c.Ladder {
		got, err := fix()
		switch {
		case err != nil:
			out = append(out, fmt.Sprintf("%s: a ladder fixture could not read a status: %v", c.Runtime, err))
		case got.Rank() < 0 || got == spec.RungNone:
			out = append(out, fmt.Sprintf("%s: a ladder fixture reported %q, which is no rung a reading comes from", c.Runtime, got))
		case got.Rank() < best.Rank():
			best = got
		}
	}
	if e.Rung.Rank() < best.Rank() {
		out = append(out, fmt.Sprintf("%s: status claims the %s rung and the highest its fixtures produced is %s: declare %s, or add a fixture that reads from %s",
			c.Runtime, e.Rung, best, best, e.Rung))
	}
	return out
}
