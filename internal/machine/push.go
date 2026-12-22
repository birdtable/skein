package machine

// [push]: how much a repo's push hook runs on this machine, for a repo whose
// gate reads it (skein's own reads it in gate skip). A machine that carries
// the load keeps the hook's every branch member, full, the default; a light
// one runs only the members that start no compiler and leaves the others to
// the hosted run, which proves each tree once.

import (
	"fmt"
	"strings"
)

// Push is [push]. Gate is PushFull, the default, or PushLight. Hosted is the
// members a light push leaves to the hosted run, by id; unset, the members
// the gate marks as ones that compile.
type Push struct {
	Gate   string   `toml:"gate"`
	Hosted []string `toml:"hosted"`
}

// [push] gate's values.
const (
	PushFull  = "full"
	PushLight = "light"
)

// Light is whether a branch push on this machine is light.
func (p Push) Light() bool { return p.Gate == PushLight }

// ParsePushGate is v as [push] gate, or SKEIN_PUSH_GATE that stands for it
// for one push, read as written: "" for unset, else one of PushGates.
func ParsePushGate(v string) (string, error) {
	switch v {
	case "", PushFull, PushLight:
		return v, nil
	}
	return "", fmt.Errorf("%q is not one of %s, %s", v, PushFull, PushLight)
}

// check is what is wrong with [push], nil for none.
func (p Push) check() []error {
	var errs []error
	if _, err := ParsePushGate(p.Gate); err != nil {
		errs = append(errs, fmt.Errorf("push.gate: %w", err))
	}
	if len(p.Hosted) > 0 && !p.Light() {
		errs = append(errs, fmt.Errorf("push.hosted names what a light push leaves to the hosted run, and push.gate is %q: set gate = %q, or delete hosted", p.Gate, PushLight))
	}
	for _, id := range p.Hosted {
		if strings.TrimSpace(id) == "" {
			errs = append(errs, fmt.Errorf("push.hosted: a member's id is empty"))
		}
	}
	return errs
}
