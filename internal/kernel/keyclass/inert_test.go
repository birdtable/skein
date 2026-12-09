package keyclass

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// mostInert is the most keys the inert list may hold. It only falls: a key
// wired, or removed, lowers it, and a release ships it at 0.
const mostInert = 0

// The inert keys are the lines of testdata/inert.txt, word for word, and
// the list only falls.
//
// What it costs when this fails: a key that does nothing is added in
// silence, and a person sets it and waits for what it never does.
func TestTheInertListOnlyFalls(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/inert.txt")
	if err != nil {
		t.Fatal(err)
	}
	listed := strings.Fields(string(b))
	if got := InertKeys(); !slices.Equal(got, listed) {
		t.Errorf("the inert keys are %v and testdata/inert.txt lists %v: keep the two the same", got, listed)
	}
	if len(listed) > mostInert {
		t.Errorf("testdata/inert.txt holds %d inert keys, more than its %d: the list only falls", len(listed), mostInert)
	}
	for _, k := range listed {
		if _, gone := Removed(k); gone {
			t.Errorf("%s is both inert and removed", k)
		}
	}
}

// A removed key's refusal names the version that removed it, and a key
// that is acted on is not inert.
func TestARemovedKeyIsRefusedByItsVersion(t *testing.T) {
	t.Parallel()
	if msg, ok := Removed("wake_window"); !ok || msg != "wake_window was removed in v0.4.0: nothing acted on it, so delete it" {
		t.Errorf("Removed(wake_window) = %q, %v", msg, ok)
	}
	if _, ok := Inert("model"); ok {
		t.Error("model is acted on and read as inert")
	}
}
