package hook

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
)

// A one-turn print-mode session ends on its own reply whatever its bind
// wake says, so the bind leaves the note held there and the Stop, whose
// block does continue the session, hands it over.
//
// What it costs when this fails: the note counts as delivered and no turn
// ever read it.
func TestAPrintModeSessionsBindLeavesTheNoteForItsStop(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "sdk-cli")
	if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: "send-1", At: at, From: "hub", Text: "take #12"}); err != nil {
		t.Fatal(err)
	}
	if code := x.run(EvSessionStart, WakeAtBind, `{"session_id": "s-1", "source": "startup"}`); code != 0 || x.err.Len() != 0 {
		t.Fatalf("the bind woke a print-mode session: exit %d, %q", code, x.err.String())
	}
	if n, _ := inbox.Pending(x.d.Dirs, "acme", "builder-2"); n != 1 {
		t.Fatalf("%d note(s) held after the bind, want 1", n)
	}
	if x.run(EvStop, "", `{"session_id": "s-1"}`); !strings.Contains(x.out.String(), "take #12") {
		t.Errorf("the Stop did not hand the note over: %q", x.out.String())
	}
}
