// Package permission is the runtime port's permission call: the flags and
// settings a runtime takes for a permission mode and its allow and deny
// lists, and the closed guards it has no way to keep.
package permission

import "github.com/birdtable/skein/internal/kernel/spec"

// Closed are the guards that hold only when the runtime blocks for them: a
// hook that fails blocks the call, and a question to a person is refused.
func Closed() []spec.Capability {
	return []spec.Capability{spec.CapGuardClosed, spec.CapAskBlock}
}

// A Grant is what a runtime takes for a permission mode: the flags its
// command line carries, the settings file it reads, and CannotHold, each
// closed guard it has no way to keep, in Closed's order, empty when it
// keeps them all.
type Grant struct {
	Flags      []string
	Settings   []byte
	CannotHold []spec.Capability
}

// A Permitter is a runtime that answers the permission call: mode is the
// permission mode, bypassPermissions among them, and allow and deny the
// agent's lists.
type Permitter interface { //nolint:iface // the port: each runtime implements it, outside this package
	Permission(mode string, allow, deny []string) (Grant, error)
}

// CannotHold is each closed guard caps lacks, in Closed's order: what a
// runtime's Permission puts in its Grant's CannotHold.
func CannotHold(caps spec.CapabilitySet) []spec.Capability {
	var out []spec.Capability
	for _, g := range Closed() {
		if !caps.Has(g) {
			out = append(out, g)
		}
	}
	return out
}
