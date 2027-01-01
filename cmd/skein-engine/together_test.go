package main

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A session's start is a write of its own, with its binding, and the events
// before and after it go in together.
//
// What it costs when this fails: a start goes in without its binding, and
// its session's calls are answered as nobody's.
func TestAStartIsNotWrittenTogetherWithOtherEvents(t *testing.T) {
	t.Parallel()
	start := spec.EventPut{Event: spec.SpoolEvent{ID: "s", Project: "acme", Agent: "builder-2", Session: "s1", Kind: spec.SpoolSessionStart, Src: spec.SrcHook,
		Data: map[string]any{"source": "startup", "pid": 7}}}
	turn := spec.EventPut{Event: spec.SpoolEvent{ID: "t", Project: "acme", Agent: "builder-2", Session: "s1", Kind: "turn.start", Src: spec.SrcHook}}
	for want, puts := range map[int][]spec.EventPut{
		1: {start, turn, turn},
		2: {turn, turn, start, turn},
		3: {turn, turn, turn},
	} {
		if n := (&fleetDatabase{}).Together(puts); n != want {
			t.Errorf("%d of %d events go in together, want %d", n, len(puts), want)
		}
	}
}
