// Package fake is a made-up runtime for the ports' tests: what a runtime
// declares, with nothing behind it to run.
package fake

import "github.com/birdtable/skein/internal/kernel/spec"

// Runtime is a made-up runtime that owns three keys of its block.
type Runtime struct{}

var _ spec.KeyOwner = Runtime{}

// OwnedKeys are its block's keys: a mode of three words, a switch and a
// list of folders.
func (Runtime) OwnedKeys() []spec.OwnedKey {
	return []spec.OwnedKey{
		{Name: "approval_mode", Type: spec.KeyString, Allowed: []string{"ask", "auto", "never"}},
		{Name: "sandbox", Type: spec.KeyBool},
		{Name: "extra_dirs", Type: spec.KeyList},
	}
}

// CheckBlock checks block against its keys.
func (r Runtime) CheckBlock(block map[string]any) []spec.BlockFinding {
	return spec.CheckOwned(r.OwnedKeys(), block)
}
