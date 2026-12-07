package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// Through the binary: an ordinary prompt, skein's brief and a
// background task's notification hold nothing; while the operator's
// /skein:focus is on the builder, an agent's note to it is held and its
// sender told, and a park by an agent is refused naming when the focus ends;
// after /skein:unfocus, or with a person at the keyboard, both go through.
//
// What it costs when this fails: a lead's note or a watch's park cuts a
// conversation the operator asked the fleet to leave alone, and the answer
// is lost, or every agent that merely took a turn is held as if they had.
func TestAnAgentsNoteAndParkWaitWhileTheOperatorIsFocusedOnTheBuilder(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine's socket is in it, held to a socket path's length
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	onDemand := strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)
	if err := os.WriteFile(roster, []byte(onDemand), 0o600); err != nil || onDemand == string(b) {
		t.Fatalf("the roster init wrote:\n%s", b)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	// the turns are rows in the running Engine, which does not own the fleet
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	_, client := engineUp(ctx, t, installedEngine(t, nil), dir, env)
	turn := func(ago time.Duration, head string) {
		t.Helper()
		e := spool.Event{TS: time.Now().Add(-ago), Project: "tidy", Agent: "builder", Kind: spool.TurnStart, Src: "hook",
			Data: map[string]any{"head": head}}
		e.V, e.ID = spool.Version, spool.NewID(e.TS)
		if err := client.PutEvent(ctx, e, nil); err != nil {
			t.Fatal(err)
		}
	}
	held := func() string {
		raw, _ := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "builder", "inbox.jsonl"))
		return string(raw)
	}
	if r := run("add", "scout", "--kind", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("add: exit %d:\n%s", r.Code, r.Out())
	}
	env["SKEIN_AGENT"] = "scout"

	// the control: no turn but the command opens the window, so the note goes through and
	// wakes the builder, whatever turns it took, a person's own typed prompt among them
	for i, head := range []string{
		"skein (wake): the notes held for you",
		"Act on skein's brief: go on with B-12",
		"<task-notification> <task-id>b1</task-id> <status>completed</status>",
		"can you look at the board again",
	} {
		turn(time.Duration(5-i)*time.Minute, head)
	}
	if r := run("send", "builder", "62 is yours", "--apply"); r.Code != 0 || strings.Contains(r.Out(), "held:") || strings.Contains(held(), `"hold"`) {
		t.Fatalf("a turn held the note: exit %d:\n%s\n%s", r.Code, r.Out(), held())
	}

	// the operator's /skein:focus, typed 5m ago
	turn(5*time.Minute, "/skein:focus")
	r := run("send", "builder", "63 is yours", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "held: builder is with you since") || !strings.Contains(held(), `"hold":"30m0s"`) {
		t.Fatalf("a note while the operator is focused on it: exit %d:\n%s\n%s", r.Code, r.Out(), held())
	}
	r = run("park", "builder", "--apply")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "with you since") || !strings.Contains(r.Out(), "until") {
		t.Errorf("a park by an agent: exit %d:\n%s", r.Code, r.Out())
	}
	led, _ := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "runs.jsonl"))
	if !strings.Contains(string(led), "held note") || !strings.Contains(string(led), `"action":"with-you"`) {
		t.Errorf("no with-you line in the ledger:\n%s", led)
	}

	// a person's own park or note is theirs
	delete(env, "SKEIN_AGENT")
	if r := run("park", "builder", "--apply"); r.Code == ending.Code(ending.Refused) && strings.Contains(r.Out(), "with you") {
		t.Errorf("a person's own park was held:\n%s", r.Out())
	}
	if r := run("send", "builder", "64 is yours", "--apply"); r.Code != 0 || strings.Contains(r.Out(), "held:") {
		t.Errorf("a person's own note was held: exit %d:\n%s", r.Code, r.Out())
	}

	// /skein:unfocus ends it: an agent's note goes through again
	env["SKEIN_AGENT"] = "scout"
	turn(time.Minute, "/skein:unfocus")
	if r := run("send", "builder", "65 is yours", "--apply"); r.Code != 0 || strings.Contains(r.Out(), "held:") {
		t.Errorf("a note after /skein:unfocus: exit %d:\n%s", r.Code, r.Out())
	}
}
