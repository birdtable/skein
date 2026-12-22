package wire

// What a pass measures again of a fleet (a watch's round's world) is kept in
// skein's cache folder by facts/derived, the build's spec.Measures, which
// the Orchestrator's code keeps and reads it through.

import "github.com/birdtable/skein/internal/facts/derived"

func wireDerived() {
	derived.Register()
}
