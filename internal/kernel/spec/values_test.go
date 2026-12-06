package spec

import (
	"testing"
	"time"
)

// An observation that could not be read is unknown, never idle (R5): no
// state, or a state with no confidence, says nothing.
func TestAnObservationUnreadSaysNothing(t *testing.T) {
	at := time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		o    Observation
		read bool
	}{
		{"reported", Observation{Handle: "acme:builder-2", State: "idle", At: at, Confidence: Reported}, true},
		{"inferred", Observation{Handle: "acme:builder-2", State: "busy", At: at, Confidence: Inferred}, true},
		{"no state", Observation{Handle: "acme:builder-2", At: at, Confidence: Reported}, false},
		{"unknown confidence", Observation{Handle: "acme:builder-2", State: "idle", At: at}, false},
		{"zero", Observation{}, false},
	} {
		if got := c.o.Read(); got != c.read {
			t.Errorf("%s: Read() = %v, want %v", c.name, got, c.read)
		}
	}
}

// The zero Confidence is Unknown, so an observation built without one is
// never taken for read.
func TestTheZeroConfidenceIsUnknown(t *testing.T) {
	var c Confidence
	if c != Unknown || Unknown >= Inferred || Inferred >= Reported {
		t.Fatalf("confidences out of order: Unknown %d, Inferred %d, Reported %d", Unknown, Inferred, Reported)
	}
}
