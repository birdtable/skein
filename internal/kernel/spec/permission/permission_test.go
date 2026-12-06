package permission_test

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/permission"
)

// fakeRuntime answers the permission call from its capability set, as a
// runtime's adapter does.
type fakeRuntime struct{ caps spec.CapabilitySet }

func (f fakeRuntime) Permission(mode string, allow, deny []string) (permission.Grant, error) {
	return permission.Grant{
		Flags:      []string{"--permission-mode", mode},
		CannotHold: permission.CannotHold(f.caps),
	}, nil
}

var _ permission.Permitter = fakeRuntime{}

// A runtime without guard-closed says, in its grant, that it cannot hold
// that closed guard, and one with both closed guards says it holds them all.
//
// What it costs when this fails: a push gate is planned as closed on a
// runtime whose failed hook lets the push through, and nobody is told.
func TestPermissionCannotHold(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		caps spec.CapabilitySet
		want []spec.Capability
	}{
		{"without guard-closed", spec.CapabilitySet{spec.CapAskBlock: true, spec.CapWaiting: true}, []spec.Capability{spec.CapGuardClosed}},
		{"with both closed guards", spec.CapabilitySet{spec.CapGuardClosed: true, spec.CapAskBlock: true}, nil},
		{"with neither", spec.CapabilitySet{}, []spec.Capability{spec.CapGuardClosed, spec.CapAskBlock}},
	} {
		g, err := fakeRuntime{c.caps}.Permission("default", []string{"Bash(go test *)"}, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !slices.Equal(g.CannotHold, c.want) {
			t.Errorf("%s: cannotHold %v, want %v", c.name, g.CannotHold, c.want)
		}
	}
}
