package cswap

// The machine's config homes as the port reads them: by label, the name
// skein gives a home everywhere outside this machine (ruling 48).

import "github.com/birdtable/skein/internal/kernel/spec"

// homeNamed is the home labelled label among hs, and false where none is.
func homeNamed(hs []spec.ConfigHome, label string) (spec.ConfigHome, bool) {
	for _, h := range hs {
		if h.Label == label {
			return h, true
		}
	}
	return spec.ConfigHome{}, false
}

// classOf is a home's billing class: a subscription, by its label.
func classOf(label string) spec.Class { return spec.Class("subscription:" + label) }
