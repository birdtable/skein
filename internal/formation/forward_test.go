package formation

import (
	"bytes"
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// The names an importer reads here are the roster's own: the lists are its
// slices, never a copy, and a forwarded function answers as the roster's.
//
// What it costs when this fails: an importer that has not moved to the
// roster reads another list, or writes another starter file, than one that
// has.
func TestTheForwardsAreTheRosters(t *testing.T) {
	t.Parallel()
	if &Runtimes[0] != &domainroster.Runtimes[0] || &Starts[0] != &domainroster.Starts[0] {
		t.Error("the runtimes or the starts are a copy of the roster's")
	}
	if !bytes.Equal(Starter("acme", "v1.0.0", "example.com/acme"), domainroster.Starter("acme", "v1.0.0", "example.com/acme")) {
		t.Error("the starter is not the roster's")
	}
	if !bytes.Equal(TeamStarter("acme", "v1.0.0", "example.com/acme", 2), domainroster.TeamStarter("acme", "v1.0.0", "example.com/acme", 2)) {
		t.Error("the team's starter is not the roster's")
	}
	for _, s := range []string{"builder-2", "Not A Name"} {
		if IsName(s) != domainroster.IsName(s) {
			t.Errorf("IsName(%q) is not the roster's", s)
		}
	}
}
