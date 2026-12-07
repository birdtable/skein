package read_test

import (
	"testing"

	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// Each session whose transcript the view lists in an agent's folder is
// that agent's, in its project, for the store to put the file in that
// fleet's record; a session the view never listed is not known.
//
// What it costs when this fails: no transcript is stored in any fleet's
// record, and each is read from its start by every process.
func TestEachListedSessionIsItsAgentsInItsProject(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := readtest.Config(t)
	cfg.Owners = read.NewSessionOwners()
	r := read.New(cfg)
	if _, err := r.Home(bg); err != nil {
		t.Fatal(err)
	}
	r.Close()
	for session, want := range map[string][2]string{
		"33333333-3333-4333-8333-333333333333": {"acme", "builder-2"},
		"11111111-1111-4111-8111-111111111111": {"acme", "hub"},
	} {
		if project, agent, ok := cfg.Owners.Resolve(session); !ok || project != want[0] || agent != want[1] {
			t.Errorf("%s is %s's %s (%v), want %s's %s", session, project, agent, ok, want[0], want[1])
		}
	}
	if _, _, ok := cfg.Owners.Resolve("99999999-9999-4999-8999-999999999999"); ok {
		t.Error("a session the view never listed is known")
	}
}
