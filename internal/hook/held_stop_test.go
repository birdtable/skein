package hook

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
)

// A note's only wake was FileChanged on the inbox, and FileChanged rides
// the OS's file events: on 29 Nov the Mac's fseventsd, at 13 GB and a full
// core, dropped most of them, so 4 notes in 10 waited minutes in sessions
// that ran and worked, while their Stop hooks still fired. A
// session's Stop delivers what is held for it too, once: they are taken, so
// the next Stop lets it stop. Notes a sender wrote only inform, so they go as
// the Stop's context, which keeps the session working without calling the
// stop an error; a batch with a note skein wrote itself still blocks.
//
// What it costs when this fails: a running agent's notes sit held until
// some later write happens to fire FileChanged, send refuses with "its hook
// has not delivered", and the sender goes round by a direct message.
func TestStopDeliversWhatFileChangedMissed(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: "send-1", At: at, From: "hub", Text: "take #12"}); err != nil {
		t.Fatal(err)
	}
	// no FileChanged: the OS dropped the write's event
	if x.run(EvStop, "", `{"session_id": "s-1"}`); strings.Contains(x.out.String(), `"decision"`) {
		t.Fatalf("an informing note blocked the stop: %q", x.out.String())
	}
	var out struct {
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	if err := json.Unmarshal(x.out.Bytes(), &out); err != nil || out.HookSpecificOutput.HookEventName != "Stop" || !strings.Contains(out.HookSpecificOutput.AdditionalContext, "take #12") {
		t.Errorf("the Stop's context does not carry the note: %q (%v)", x.out.String(), err)
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "builder-2"); n != 0 {
		t.Errorf("%d note(s) still held after the Stop delivered them", n)
	}
	if x.run(EvStop, "", `{"session_id": "s-1", "stop_hook_active": true}`); x.out.Len() != 0 {
		t.Errorf("the next Stop blocked again with nothing held: %q", x.out.String())
	}
}

// A batch with a note skein wrote itself is still a block: the delivery an
// informing batch gets is for senders' notes alone.
func TestStopStillBlocksOnANoteSkeinWroteItself(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	for _, n := range []inbox.Note{
		{ID: "send-1", At: at, From: "hub", Text: "take #12"},
		{ID: "watch-1", At: at, From: "skein", Text: "your stand-down was refused"},
	} {
		if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", n); err != nil {
			t.Fatal(err)
		}
	}
	if x.run(EvStop, "", `{"session_id": "s-1"}`); !strings.Contains(x.out.String(), `"decision":"block"`) || !strings.Contains(x.out.String(), "take #12") {
		t.Fatalf("a blocker did not block, or dropped the sender's note: %q", x.out.String())
	}
}
