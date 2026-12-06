package roster

// A runtime that holds no hooks gets a configuration version whose hooks
// part is none (ruling 10): the roster's hooks are what skein would set, and
// on such a runtime none of them runs, so the record never implies a guard
// that did not exist (#2334).

import (
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// HoldsHooks is whether caps holds a capability that runs through hooks:
// a guard, the ask block, wake, stop block, waiting, messaging or the output
// rewrite. A runtime that holds none runs no hook of skein's.
func HoldsHooks(caps spec.CapabilitySet) bool {
	return slices.ContainsFunc([]spec.Capability{
		spec.CapGuardDynamic, spec.CapGuardClosed, spec.CapAskBlock, spec.CapWakeIdle,
		spec.CapStopBlock, spec.CapWaiting, spec.CapMessaging, spec.CapOutputRewrite,
	}, caps.Has)
}

// ForCaps is in with its hooks dropped when caps holds no hooks, so the
// version's hooks part is the empty marker; otherwise in as it is. It
// changes nothing in in.
func ForCaps(in Inputs, caps spec.CapabilitySet) Inputs {
	if !HoldsHooks(caps) {
		in.Hooks = nil
	}
	return in
}
