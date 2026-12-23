package cmd

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The watch is told which agents' contexts were not read, which is not one
// read and low, and the watch says once that a round read none.
func TestAnUnreadContextReachesTheWatch(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	r := newFleetRound(d, &formation.Formation{Project: "acme"}, roster.Machine{}, window{}, time.Now())
	low := 1000
	var g fleet
	for name, s := range map[string]AgentStatus{
		"read":            {State: "working", Context: &low},
		"unread":          {State: "working"},
		"unknown":         {},
		"held-unread":     {State: "held by you"},
		"exited-unread":   {State: "exited"},
		"unknown-but-low": {Context: &low},
		"rise-unread":     {State: "working", Context: &low, ContextRise: &spec.ContextRise{Unread: true}},
	} {
		g.gatherAgent(context.Background(), r, formation.Agent{Name: name}, s)
	}
	// an agent that is down has no climb to keep open; one whose state was not
	// read may be running, and is not told twice for it
	if want := map[string]bool{"unread": true, "unknown": true, "unknown-but-low": true, "rise-unread": true}; !maps.Equal(g.contextUnread, want) {
		t.Errorf("contexts unread: %v, want %v", g.contextUnread, want)
	}
	said := contextsUnread([]string{"the session list: unread", "the agents' contexts: skein-engine did not answer"})
	if said != "the agents' contexts: skein-engine did not answer" {
		t.Errorf("what a round says of the contexts it did not read: %q", said)
	}
}
