// Package notify is the operator channels' registry: the Notifier a machine's
// configured address names, and the warning for a machine that names none.
// One package holds each adapter, adapters/notify/ntfy today. The empty channel is
// no adapter: it is the registry naming no Notifier, so nothing is sent until
// a person names one It takes the address as a value and imports no machine
// or config: the callers read machine.toml.
package notify

import (
	"github.com/birdtable/skein/internal/adapters/notify/ntfy"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// FromMachine is the operator channel machine.toml's [notify] address
// names: ntfy for a topic URL, nil for none.
func FromMachine(url string) spec.Notifier {
	if url == "" {
		return nil
	}
	return ntfy.Ntfy{URL: url}
}

// Missing is the warning for a machine.toml that sets no operator channel,
// empty when one is set. The watch tells the operator what only a
// person can answer; with no channel nothing reaches them, and the plan and
// doctor say so.
func Missing(url string) string {
	if FromMachine(url) != nil {
		return ""
	}
	return "machine.toml has no [notify] ntfy: no notice reaches the operator (a dialog an agent waits on, a stall); set ntfy = \"https://box.example.com/skein\" under [notify]"
}

// Register gives c the registry: cmd/skein's wire() calls it, the one place
// that names the adapters.
func Register(c *spec.Channels) {
	c.For, c.Missing = FromMachine, Missing
}
