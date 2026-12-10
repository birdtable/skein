package main

// What a pass measures again of a fleet (a watch's round's world) is kept in
// skein's cache folder by facts/derived, the build's spec.Measures, which
// the Orchestrator's code keeps and reads it through.

import "github.com/birdtable/skein/internal/facts/derived"

func init() { //nolint:gochecknoinits // wires the measures' port, one file per adapter's wiring
	derived.Register()
}
