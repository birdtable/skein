// Package runtimetest is the contract every runtime adapter runs over its
// declared capabilities.
package runtimetest

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Fixture exercises one capability of an adapter. For a capability
// declared on or partial it returns nil when the behaviour happened (a
// closed guard blocked on failure, a wake reached an idle session); for one
// declared off it returns the error the adapter refuses the call with.
type Fixture func() error

// A CapsCase is one adapter's declaration and a fixture for each
// capability it declares anything but off, and for each it declares off.
type CapsCase struct {
	// Runtime names the adapter in the suite's findings.
	Runtime string
	// Declared is the adapter's declaration of every capability.
	Declared spec.Caps
	// Fixtures is one per capability declared on or partial, and per one
	// declared off, keyed by capability.
	Fixtures map[spec.Capability]Fixture
	// Ladder is one fixture per rung the adapter's status is read from,
	// each saying which rung its reading came from (ladder.go). Needed
	// where status is declared on or partial.
	Ladder []RungFixture
}

// Faults is what the case does not keep, in spec.Capabilities' order: a
// declaration that does not validate, a capability declared on or partial
// that no fixture exercises or whose fixture fails, one declared off whose
// fixture does not refuse or refuses without the declared reason, a
// fixture for no capability, and a status rung claimed above the highest
// rung a ladder fixture produced.
func (c CapsCase) Faults() []string {
	var out []string
	if err := c.Declared.Validate(); err != nil {
		out = append(out, c.Runtime+": "+err.Error())
	}
	for _, name := range spec.Capabilities {
		e, declared := c.Declared[name]
		if !declared {
			continue
		}
		fix := c.Fixtures[name]
		switch {
		case fix == nil && e.State == spec.CapOff:
			out = append(out, fmt.Sprintf("%s: %s is declared off and no fixture calls it to see it refused: add one", c.Runtime, name))
		case fix == nil:
			out = append(out, fmt.Sprintf("%s: %s is declared %s and no fixture produces its behaviour: add one, or declare it off with its reason", c.Runtime, name, e.State))
		case e.State == spec.CapOff:
			err := fix()
			switch {
			case err == nil:
				out = append(out, fmt.Sprintf("%s: %s is declared off and the call was not refused", c.Runtime, name))
			case !strings.Contains(err.Error(), e.Reason):
				out = append(out, fmt.Sprintf("%s: %s is declared off, and the refusal %q does not carry the declared reason %q", c.Runtime, name, err.Error(), e.Reason))
			}
		default:
			if err := fix(); err != nil {
				out = append(out, fmt.Sprintf("%s: %s is declared %s and its fixture shows otherwise: %v", c.Runtime, name, e.State, err))
			}
		}
	}
	for name := range c.Fixtures {
		if !slices.Contains(spec.Capabilities, name) {
			out = append(out, fmt.Sprintf("%s: a fixture for %s, which is no capability", c.Runtime, name))
		}
	}
	return append(out, c.ladderFaults()...)
}

// Caps fails t once for each fault of the case, as the Runtime port's
// contract suite fails for a promise broken.
//
// What it costs when this fails: a runtime declares a capability nothing
// checks, and plan and doctor plan around a promise it does not keep.
func Caps(t *testing.T, c CapsCase) {
	t.Helper()
	for _, f := range c.Faults() {
		t.Error(f)
	}
}
