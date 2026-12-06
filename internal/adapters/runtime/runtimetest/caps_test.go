package runtimetest

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// declared is every capability on, but the account, off with its reason.
func declared() spec.Caps {
	c := spec.Caps{}
	for _, name := range spec.Capabilities {
		c[name] = spec.CapEntry{State: spec.CapOn, Reason: "held"}
	}
	c[spec.CapAccount] = spec.CapEntry{State: spec.CapOff, Reason: "reads no account"}
	c[spec.CapStatus] = spec.CapEntry{State: spec.CapOn, Reason: "held", Rung: spec.RungHooks}
	return c
}

func fixtures() map[spec.Capability]Fixture {
	f := map[spec.Capability]Fixture{}
	for _, name := range spec.Capabilities {
		f[name] = func() error { return nil }
	}
	f[spec.CapAccount] = func() error { return errors.New("account: reads no account") }
	return f
}

// The suite fails an adapter that declares the guard closed on and has no
// fixture that blocks, naming the capability; it fails one whose fixture
// shows the opposite, one declared off whose call goes through or is
// refused without its reason, and a fixture for no capability; and it
// passes an adapter that keeps every promise.
//
// What it costs when this fails: a declaration nothing checks drifts, and
// plan and doctor trust a capability the adapter does not hold.
func TestCapsSuiteFailsADeclarationNoFixtureKeeps(t *testing.T) {
	t.Parallel()
	whole := CapsCase{Runtime: "fake", Declared: declared(), Fixtures: fixtures(), Ladder: []RungFixture{reads(spec.RungHooks)}}
	if got := whole.Faults(); len(got) != 0 {
		t.Fatalf("an adapter that keeps every promise failed: %v", got)
	}
	cases := []struct {
		name string
		edit func(*CapsCase)
		want string
	}{
		{"no blocking fixture", func(c *CapsCase) { delete(c.Fixtures, spec.CapGuardClosed) }, "guard-closed is declared on and no fixture produces its behaviour"},
		{"a fixture that does not block", func(c *CapsCase) {
			c.Fixtures[spec.CapGuardClosed] = func() error { return errors.New("the call went through") }
		}, "guard-closed is declared on and its fixture shows otherwise: the call went through"},
		{"off with no fixture", func(c *CapsCase) { delete(c.Fixtures, spec.CapAccount) }, "account is declared off and no fixture calls it"},
		{"off and not refused", func(c *CapsCase) { c.Fixtures[spec.CapAccount] = func() error { return nil } }, "account is declared off and the call was not refused"},
		{"off refused without its reason", func(c *CapsCase) { c.Fixtures[spec.CapAccount] = func() error { return errors.New("no") } }, "does not carry the declared reason"},
		{"a fixture for no capability", func(c *CapsCase) { c.Fixtures["nothing"] = func() error { return nil } }, "nothing, which is no capability"},
		{"a capability left undeclared", func(c *CapsCase) { delete(c.Declared, spec.CapWakeIdle) }, "wake-idle: not declared"},
	}
	for _, tc := range cases {
		c := CapsCase{Runtime: "fake", Declared: declared(), Fixtures: fixtures()}
		tc.edit(&c)
		if got := strings.Join(c.Faults(), "\n"); !strings.Contains(got, tc.want) {
			t.Errorf("%s: faults %q do not say %q", tc.name, got, tc.want)
		}
	}
}
