package engineclient

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// Every method of the client that takes a context and is not named here as a
// read, or as a write a left step still owes, is refused for a step that was
// left, before the socket. A method added later is held to it until it is
// named.
//
// What it costs when this fails: a round its fleet gave up on writes its rows
// after the next round has begun, so a message is sent twice or an agent
// started twice.
func TestNoRowIsWrittenForAStepThatWasLeft(t *testing.T) {
	t.Parallel()
	c := AtSocket(isolate.TempDir(t))
	reads := []string{"AgentStates", "AgentsShown", "AnchorState", "Anchors", "Answering", "Applied", "AppLooked", "AskHook", "Await", "Binding", "Bindings", "Config", "Contexts",
		"DatabaseSchemas", "DatabaseSizes", "EventsAfter", "EventsEach", "EventsOfKind", "FactsHeld", "Fleets", "FleetHeldNotes", "Follow", "Held", "HeldNotes",
		"HeldNotesWithin", "HeldStarts", "Holds", "Instance", "Instances", "JobPeaks", "JobRuns", "Jobs", "Keeping", "Last", "LastGiven", "LastHooks", "LastProof", "Launch",
		"Ledger", "LedgerAfter", "LedgerPicked", "Log", "MachineEventSums", "NoteWithin", "OpenNotices", "OwnRun", "Pending", "Projects", "Queued", "Reading", "Report",
		"RoomHeld", "StartedConfig", "Up", "Usage", "Waits"}
	owed := []string{
		"ReleaseRoom", // the place a start claimed, let go also once its step was left
		"Done",        // the answer to a Command, of the loop that asked for it
	}
	checked := []string{"PutHolds", "PutGiven"} // refuse zero values themselves, so called below
	var writes []string
	ctx := reflect.TypeFor[context.Context]()
	for m := range reflect.TypeOf(c).Methods() {
		if m.Type.NumIn() > 1 && m.Type.In(1) == ctx && !slices.Contains(slices.Concat(reads, owed, checked), m.Name) {
			writes = append(writes, m.Name)
		}
	}
	leftstep.Refused(t, c, writes...)
	left := leftstep.Context(t)
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	if err := c.PutHolds(left, []spec.StopHold{{Project: "acme", Agent: "hub", By: "stop", At: at}}, true); !errors.Is(err, step.ErrLeft) {
		t.Errorf("PutHolds for a step that was left: %v, want it refused", err)
	}
	if err := c.PutGiven(left, "acme", "box", spec.Given{}); !errors.Is(err, step.ErrLeft) {
		t.Errorf("PutGiven for a step that was left: %v, want it refused", err)
	}
	for name, err := range map[string]error{
		"ReleaseRoom": c.ReleaseRoom(left, "box", "start", "acme/hub"),
		"Done":        c.Done(left, spec.EngineApplied{}),
	} {
		if err == nil || errors.Is(err, step.ErrLeft) {
			t.Errorf("%s for a step that was left: %v, want it asked of the Engine, which is down here", name, err)
		}
	}
}
