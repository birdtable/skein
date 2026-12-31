//go:build cgo

package main

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/answer"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What the Engine writes of its own accord goes by message: a note it took,
// the end of a session whose process is gone, and whether a long note's file
// is still named by a note.
//
// What it costs when this fails: an agent whose process ended reads as
// working, a note's row is lost, or the file of a note nobody read is removed.
func TestTheEnginesOwnWritesGoByMessage(t *testing.T) {
	t.Parallel()
	ctx, at := t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	w := fleetWriter(t)
	client := clientOf(w)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(client.PutMessage(ctx, spec.HostMessage{ID: "m-1", Project: "acme", Machine: "box", From: "lead", To: "hub", Text: "hello", At: at}))
	check(w.PutAgentState(ctx, spec.AgentState{Project: "acme", Agent: "hub", Machine: "box", State: "running",
		Session: "s-1", Launcher: "tmux", Since: at, Seen: at}))
	check(client.EndSession(ctx, "acme", "hub", "s-1", at.Add(time.Minute)))
	states, err := w.AgentStates(ctx, "acme")
	check(err)
	if len(states) != 1 || states[0].State != "stopped" {
		t.Errorf("after its session's end the agent is %+v, want stopped", states)
	}
	if err := client.EndSession(ctx, "acme", "hub", "", at); err == nil {
		t.Error("an end that names no session was taken")
	}
	if needed, err := client.NoteNeeded(ctx, "/acme/notes/long.md", at); err != nil || needed {
		t.Errorf("a file no note names is needed: %v (%v)", needed, err)
	}
}

// The Engine's list of fleets is handed to and taken from by message, and
// each message sent again answers as it first did.
//
// What it costs when this fails: a fleet handed over once is said not to have
// changed, so its loop is not started, or one taken off stays the Engine's.
func TestTheFleetListIsWrittenByMessage(t *testing.T) {
	t.Parallel()
	ctx, w := t.Context(), machineWriter(t)
	var sent []spec.DatabaseMessage
	var first []spec.DatabaseAnswer
	client := databaseclient.New(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		a := answer.Message(ctx, w, m)
		sent, first = append(sent, m), append(first, a)
		return a, nil
	}, "run-1")
	acme := spec.Fleet{Name: "acme", File: "/acme/skein.toml", Env: map[string]string{"ACME_REGION": "north"}}
	for i, want := range []bool{true, false} {
		if changed, err := client.HandFleet(ctx, acme); err != nil || changed != want {
			t.Errorf("hand %d changed %v (%v), want %v", i, changed, err, want)
		}
	}
	if list, err := client.FleetList(ctx); err != nil || len(list) != 1 || !reflect.DeepEqual(list[0].Env, acme.Env) {
		t.Errorf("the list is %+v (%v), want acme with its environment", list, err)
	}
	if taken, err := client.TakeFleet(ctx, "acme"); err != nil || !taken {
		t.Errorf("take: %v (%v), want it taken", taken, err)
	}
	for i, m := range sent {
		if m.Name == "FleetList" {
			continue
		}
		if a := answer.Message(ctx, w, m); !reflect.DeepEqual(a, first[i]) {
			t.Errorf("%s sent again answered %s, first %s", m.Name, a.Results, first[i].Results)
		}
	}
	if list, err := client.FleetList(ctx); err != nil || len(list) != 0 {
		t.Errorf("the hand sent again left %+v (%v), want none", list, err)
	}
}
