package codex

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// unbuilt is the reason for a capability codex can hold (the other-runtimes
// design, table 2) that this adapter does not build.
const unbuilt = "not built in the codex adapter"

// guardClosedGap is why codex has no closed guard (G-293, R9): its PreToolUse
// hook fails open, so the push and the ask are held by a deny set at launch.
const guardClosedGap = "G-293: codex's PreToolUse hook fails open on a spawn error, a timeout or a bad output (openai/codex#41979), so a gate that cannot run lets the call through"

// Declared is codex's declaration of every capability, the one table plan,
// doctor and the contract suite read. Everything is off until built, each
// with its reason, so no feature plans around a promise the adapter does not
// keep; guard-closed stays off until codex has a fail-closed option.
func Declared() spec.Caps {
	off := func(why string) spec.CapEntry { return spec.CapEntry{State: spec.CapOff, Reason: why} }
	caps := spec.Caps{}
	for _, c := range spec.Capabilities {
		caps[c] = off(unbuilt)
	}
	caps[spec.CapStatus] = spec.CapEntry{State: spec.CapOff, Reason: unbuilt, Rung: spec.RungNone}
	caps[spec.CapGuardClosed] = off(guardClosedGap)
	caps[spec.CapMessaging] = off("codex has no messages between sessions: the inbox and codex queue only")
	caps[spec.CapAccount] = off("the runtime reads no account: usage is read from the account switcher, outside the runtime")
	return caps
}

// Refuse is the error a call for capability c is refused with when the
// declaration has it off, carrying the declared reason, and nil when it is
// not off.
func Refuse(c spec.Capability) error {
	if e := Declared()[c]; e.State == spec.CapOff {
		return fmt.Errorf("codex does not hold %s: %s", c, e.Reason)
	}
	return nil
}
