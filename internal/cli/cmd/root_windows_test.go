package cmd

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// An elevated token reads as uid 0, so R6 refuses an elevated Windows
// console with root's words, and an ordinary one keeps the uid the system
// gave, -1 there, which runs (#3458).
//
// What it costs when this fails: an elevated console on Windows starts a
// fleet whose state an ordinary account cannot use, as `sudo skein` would.
func TestAnElevatedTokenIsRefusedAsRoot(t *testing.T) {
	for _, c := range []struct {
		elevated  bool
		uid, want int
	}{{true, -1, 0}, {false, -1, -1}, {false, 501, 501}, {false, 0, 0}} {
		if got := asRoot(c.elevated, c.uid); got != c.want {
			t.Errorf("asRoot(%v, %d) = %d, want %d", c.elevated, c.uid, got, c.want)
		}
	}
	was := UID
	t.Cleanup(func() { UID = was })
	UID = func() int { return asRoot(true, -1) }
	if RefuseRoot() != ending.Code(ending.Refused) {
		t.Error("an elevated run is not refused")
	}
	UID = func() int { return asRoot(false, -1) }
	if RefuseRoot() != 0 {
		t.Error("an ordinary Windows run is refused")
	}
}
