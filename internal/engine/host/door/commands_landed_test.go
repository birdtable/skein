package door

import (
	"net/http"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A caller that waits on its Command is answered, not done, as soon as its
// worker says one more action landed, with every one so far; it is not
// answered again for what it was told, and a word that says no more, one of
// a Command answered already and one of none are told apart.
//
// What it costs when this fails: skein agent start says nothing for minutes, or
// asks the Engine in a loop for what it knows.
func TestACallerIsAnsweredAsItsCommandsActionsLand(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	s := commandDoor(t, &now)
	served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil) // the worker has asked
	var q spec.EngineQueued
	if code := served(t, s, http.MethodPost, ApplyPath, startCmd("d"), &q); code != http.StatusOK {
		t.Fatalf("the Command: %d", code)
	}
	served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil) // the worker takes it
	hub, lead := spec.EngineAction{Action: "started hub", Outcome: spec.EngineActionDone}, spec.EngineAction{Action: "started lead", Outcome: spec.EngineActionDone}
	land := func(id string, so ...spec.EngineAction) int {
		return served(t, s, http.MethodPost, LandedPath, spec.EngineLanded{Contract: spec.DoorVersion, ID: id, Actions: so}, nil)
	}
	type reply struct {
		code int
		q    spec.EngineQueued
		took time.Duration
	}
	ask := func(wait string) reply {
		var r reply
		began := time.Now()
		r.code = served(t, s, http.MethodGet, AppliedPath+"/"+q.ID+"?wait="+wait, nil, &r.q)
		r.took = time.Since(began)
		return r
	}
	waiting := make(chan reply, 1)
	go func() { waiting <- ask("30s") }()
	if code := land(q.ID, hub); code != http.StatusOK {
		t.Fatalf("the first action: %d", code)
	}
	if r := <-waiting; r.code != http.StatusAccepted || len(r.q.Landed) != 1 || r.q.Landed[0] != hub || r.took > 20*time.Second {
		t.Errorf("as hub landed: %+v, want 202 with hub, at once", r)
	}
	if code := land(q.ID, hub); code != http.StatusOK {
		t.Errorf("the same word again: %d, want 200", code)
	}
	if r := ask("50ms"); r.code != http.StatusAccepted || r.took < 50*time.Millisecond {
		t.Errorf("with nothing new: %+v, want 202 after its wait", r)
	}
	land(q.ID, hub, lead)
	if r := ask("30s"); len(r.q.Landed) != 2 || r.q.Landed[1] != lead || r.took > 20*time.Second {
		t.Errorf("lead landed between two asks: %+v, want both, at once", r)
	}
	served(t, s, http.MethodPost, AppliedPath, spec.EngineApplied{Contract: spec.DoorVersion, ID: q.ID, Actions: []spec.EngineAction{hub, lead}}, nil)
	if r := ask("30s"); r.code != http.StatusOK || r.took > 20*time.Second {
		t.Errorf("done: %+v, want 200 at once", r)
	}
	if code := land(q.ID, hub, lead, hub); code != http.StatusConflict {
		t.Errorf("a word after the answer: %d, want 409", code)
	}
	if code := land("nope", hub); code != http.StatusNotFound {
		t.Errorf("a word of no Command: %d, want 404", code)
	}
}
