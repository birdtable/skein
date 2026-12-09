package spec

import "testing"

// The door's number is doorPinned in a build that links none, as every
// build skein ships, and a test's build gives it another only as a number
// above 0; anything else it is given is the pinned number.
//
// What it costs when this fails: a shipped skein speaks a door number
// door_numbers.txt never gave, or a test's two builds speak one number and
// the test of a mismatch holds nothing.
func TestTheDoorNumberIsPinnedUnlessATestBuildSetsIt(t *testing.T) {
	t.Parallel()
	if doorBuilt != "" || DoorVersion != doorPinned {
		t.Errorf("this build linked doorBuilt %q, so DoorVersion is %d, want %d", doorBuilt, DoorVersion, doorPinned)
	}
	for built, want := range map[string]int{"": doorPinned, "7": 7, "0": doorPinned, "-2": doorPinned, "two": doorPinned, " 3": doorPinned} {
		if got := doorNumber(built); got != want {
			t.Errorf("doorNumber(%q) = %d, want %d", built, got, want)
		}
	}
}
