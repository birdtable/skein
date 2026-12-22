package cmd

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The watch is told which agents' contexts were not read, which is not one
// read and low, and the watch says once that a round read none.
func TestAnUnreadContextReachesTheWatch(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	r := newFleetRound(d, &formation.Formation{Project: "acme"}, machine.Config{}, window{}, time.Now())
	low := 1000
	var g fleet
	g.gatherAgent(context.Background(), r, formation.Agent{Name: "builder"}, AgentStatus{Context: &low})
	g.gatherAgent(context.Background(), r, formation.Agent{Name: "builder-2"}, AgentStatus{})
	if want := map[string]bool{"builder-2": true}; !maps.Equal(g.contextUnread, want) {
		t.Errorf("contexts unread: %v, want %v", g.contextUnread, want)
	}
	said := contextsUnread([]string{"the session list: unread", "the agents' contexts: skein-engine did not answer"})
	if said != "the agents' contexts: skein-engine did not answer" {
		t.Errorf("what a round says of the contexts it did not read: %q", said)
	}
}
