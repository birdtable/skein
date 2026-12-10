package spec

import (
	"strings"
	"testing"
)

// A handle that was never recorded is said as that, not as a blank
// "'s handle for  was given to superset" (B-604).
func TestAnEmptyHandleIsSaidInWords(t *testing.T) {
	t.Parallel()
	err := CheckHandle("superset", Handle{})
	if err == nil || !strings.Contains(err.Error(), "no handle was recorded") || strings.Contains(err.Error(), "was given to") {
		t.Errorf("%v", err)
	}
	if err := CheckHandle("superset", Handle{Launcher: "tmux", Agent: "builder", Key: "k", Version: HandleVersion}); err == nil || !strings.Contains(err.Error(), "builder") {
		t.Errorf("%v", err)
	}
}
