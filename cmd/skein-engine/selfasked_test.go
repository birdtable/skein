package main

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
)

// stillAsked is the routes skein-engine still asks of its own door, each with
// why it stays. Any other is work that belongs in this process (ownports.go,
// ownrows.go, ownmachine.go, owndoor.go).
var stillAsked = map[string]string{ //nolint:gochecknoglobals // one list, read by one check
	"GET /up":      "the watchdog and the lock holder's check test the door itself",
	"GET /pending": "it hands a Command to the fleet's loop, which stays a call to the door",
}

// askedNothingOfItself lets the fleet go and fails for each route the Engine
// in the state folder state counts as asked by itself, but those that stay.
// Letting go ends the fleet's loop first: the door counts a call once it is
// answered, and the stream is answered only as its reader hangs up, which is
// watched for a second.
//
// What it costs when this fails: a loop asks its own Engine over its socket,
// which loses the data once the door's read routes are gone.
func askedNothingOfItself(ctx context.Context, t *testing.T, state, fleet string) {
	t.Helper()
	door := engineclient.At(state)
	if _, err := door.LetGo(ctx, fleet); err != nil {
		t.Fatalf("letting %s go: %v", fleet, err)
	}
	for until := time.Now().Add(time.Second); ; {
		run, err := engineclient.AtSocket(state).OwnRun(ctx)
		if err != nil {
			t.Fatalf("the Engine's own run: %v", err)
		}
		if len(run.Routes) == 0 {
			t.Fatal("the Engine counted no call at all, so it says nothing of its own")
		}
		found := false
		for _, r := range run.Routes {
			if _, stays := stillAsked[r.Route]; r.Asker == name && !stays {
				found = true
				t.Errorf("skein-engine asked its own door %s, %d times", r.Route, r.Calls)
			}
		}
		if found || time.Now().After(until) {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("watching what skein-engine asks: %v", ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}
