package hook

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
)

// Notes that are all quiet, notices that ask for nothing, wake no one:
// the FileChanged hook exits 0 and says nothing, and leaves them held. The
// next note that asks for something wakes the session, and they come with it.
//
// What it costs when this fails: every "nothing for you to do" is a Stop hook
// blocking error that forces a lead's turn, 3,383 in a week across the fleet.
func TestQuietNotesWakeNoOneAndComeWithTheNextNoteThatAsks(t *testing.T) { //nolint:paralleltest // serial: its fixture sets XDG_STATE_HOME and XDG_DATA_HOME
	x := newFixture(t, "shop-lead", "building")
	path, _ := inbox.Path(x.d.Dirs, "acme", "shop-lead")
	payload := `{"hook_event_name":"FileChanged","file_path":` + quote(path) + `,"event":"change"}`
	if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "shop-lead", inbox.Note{ID: "q", At: at, From: "skein", Text: "your note was dropped", Quiet: true}); err != nil {
		t.Fatal(err)
	}
	if code := x.run("FileChanged", "", payload); code != 0 || x.err.Len() != 0 {
		t.Fatalf("a quiet note woke the session: exit %d %q", code, x.err.String())
	}
	if notes, _, err := inbox.Held(x.d.Dirs, "acme", "shop-lead"); err != nil || len(notes) != 1 {
		t.Fatalf("the quiet note was not left held: %+v %v", notes, err)
	}
	if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "shop-lead", inbox.Note{ID: "send-1", At: at, From: "hub", Text: "B-1 is yours"}); err != nil {
		t.Fatal(err)
	}
	if code := x.run("FileChanged", "", payload); code != 2 || !strings.Contains(x.err.String(), "B-1 is yours") || !strings.Contains(x.err.String(), "your note was dropped") {
		t.Fatalf("the next note's wake: exit %d %q", code, x.err.String())
	}
	if notes, _, err := inbox.Held(x.d.Dirs, "acme", "shop-lead"); err != nil || len(notes) != 0 {
		t.Errorf("left held after the wake: %+v %v", notes, err)
	}
}
