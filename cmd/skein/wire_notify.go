package main

// The operator channel the watch and the plan reach, each send
// recorded.

import (
	"github.com/birdtable/skein/internal/adapters/notify"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	notify.Register(&spec.Channel)
	raw := spec.Channel.For
	spec.Channel.For = func(addr string) spec.Notifier {
		n := raw(addr)
		if n == nil {
			return nil
		}
		w, err := edges.WrapNotify(n, recorder)
		if err != nil {
			panic(err) // a link that conflicts with one held is a wiring bug
		}
		return w
	}
}
