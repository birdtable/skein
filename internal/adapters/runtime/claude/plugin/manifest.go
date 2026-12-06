// Package plugin reads the manifest of a skein plugin a host has installed, .claude-plugin/plugin.json,
// for the hook contract it was built for (#215, G-513): a host's plugin and skein binary run the
// hooks while skein runs its own build elsewhere, and a plugin of another contract reads a brief
// and events it was not built for. It reads bytes it is handed and touches no file.
package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// MaxManifest is the most of a manifest read: skein's is a few hundred bytes.
const MaxManifest = 64 << 10

// ErrNoContract is a manifest that names no hook contract: a plugin written before the manifest
// carried one, built for a contract nobody can say.
var ErrNoContract = errors.New("the plugin's manifest names no hookContract: it was written before the manifest carried one")

// Contract is the hook contract the manifest b says its plugin was built for.
func Contract(b []byte) (int, error) {
	if len(b) > MaxManifest {
		return 0, fmt.Errorf("the plugin's manifest is %d bytes, past the %d read", len(b), MaxManifest)
	}
	var m struct {
		HookContract json.RawMessage `json:"hookContract"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return 0, fmt.Errorf("the plugin's manifest: %w", err)
	}
	if m.HookContract == nil || string(m.HookContract) == "null" {
		return 0, ErrNoContract
	}
	n, err := strconv.Atoi(string(m.HookContract))
	if err != nil || n < 1 {
		return 0, fmt.Errorf("the plugin's manifest names hookContract %s, not a contract version", m.HookContract)
	}
	return n, nil
}

// A MismatchError is a plugin built for another hook contract than the skein that would run it.
type MismatchError struct {
	Plugin, Skein int
}

func (e *MismatchError) Error() string {
	return fmt.Sprintf("the plugin is built for hook contract %d and this skein for %d: install the plugin of this skein's release", e.Plugin, e.Skein)
}

// Check refuses the manifest b unless its plugin was built for contract, the hook contract of the
// skein that would run it: a mismatch either way is a *MismatchError naming both, and a manifest
// that names none, or can't be read, is refused as it is.
func Check(b []byte, contract int) error {
	got, err := Contract(b)
	if err != nil {
		return err
	}
	if got != contract {
		return &MismatchError{Plugin: got, Skein: contract}
	}
	return nil
}
