package fake

import (
	"testing"

	"github.com/birdtable/skein/internal/adapters/notify"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// The channel registry cmd/skein wires keeps the Notifier slot's promises:
// the empty channel is no Notifier, and a warning (#872).
//
// What it costs when this fails: a machine with no channel gets a Notifier
// whose every notice fails, and the operator hears nothing of it.
func TestTheChannelRegistryKeepsTheNotifierContract(t *testing.T) {
	contract.Notifier(t, func(*testing.T) contract.NotifierCase {
		var c spec.Channels
		notify.Register(&c)
		return contract.NotifierCase{Channels: c, Addr: "https://box.example.com/skein"}
	})
}
