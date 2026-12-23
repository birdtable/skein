package reasons

import (
	"strings"
	"testing"
)

// In the fleet's own folder the line says Here, never the folder ".".
//
// What it costs when this fails: a person reads "In ., run:".
func TestNotKeptInTheFleetsOwnFolderSaysHere(t *testing.T) {
	t.Parallel()
	if got := NotKept("acme", ".", ""); !strings.Contains(got, "agents. Here, run: ") {
		t.Errorf("in the folder itself: %q", got)
	}
	if got := NotKept("acme", "/srv/acme", ""); !strings.Contains(got, "agents. In /srv/acme, run: ") {
		t.Errorf("elsewhere: %q", got)
	}
}
