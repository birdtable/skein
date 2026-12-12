package observe

import (
	"testing"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An agent's CPU seconds are the samples' added; one with no sample has none.
//
// What it costs when this fails: status shows 0 s for a seat whose CPU was
// never read, and a person reads an idle seat where it was unknown.
func TestCPUSecondsAreSummedAndAnUnreadAgentHasNone(t *testing.T) {
	t.Parallel()
	sample := func(all, outside float64) spec.SpoolEvent {
		return spec.SpoolEvent{Kind: spec.SpoolSample, Data: map[string]any{engine.KeyCPU: all, engine.KeyCPUOutside: outside}}
	}
	footprintOnly := spec.SpoolEvent{Kind: spec.SpoolSample, Data: map[string]any{"footprint": 5.0}}
	got := cpuOf([]spec.SpoolEvent{sample(30, 10), footprintOnly, sample(12, 0)})
	if got == nil || got.Seconds != 42 || got.Outside != 10 || got.Window != CPUWindow {
		t.Errorf("cpuOf = %+v, want 42 s, 10 outside, over %v", got, CPUWindow)
	}
	if got := cpuOf([]spec.SpoolEvent{footprintOnly}); got != nil {
		t.Errorf("cpuOf without a CPU sample = %+v, want none", got)
	}
}
