package door

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet's bindings listed in one read take the fleet's
// unsent events in once, where the same agents read one at a time take them
// in once each.
//
// What it costs when this fails: a round over a roster of N agents scans
// the fleet's unsent folder N times before it reads the first row.
func TestAListReadTakesTheFleetInOnce(t *testing.T) {
	t.Parallel()
	ask := spec.EngineLaunchAsk{Project: "acme"}
	k := &keeper{}
	_, _ = bindingList(t.Context(), k, ask)
	if len(k.taken) != 1 {
		t.Errorf("one list read took the fleet in %d times, want 1", len(k.taken))
	}
	k = &keeper{}
	for _, agent := range []string{"a", "b", "c", "d"} {
		_, _ = bindingRead(t.Context(), k, spec.EngineLaunchAsk{Project: "acme", Name: agent})
	}
	if len(k.taken) != 4 {
		t.Errorf("four single reads took the fleet in %d times, want 4: the list is the one that saves them", len(k.taken))
	}
}
