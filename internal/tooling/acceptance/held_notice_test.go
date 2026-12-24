package acceptance

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// heldID is the id send says it posted the note as, to any agent.
var heldID = regexp.MustCompile(`posted to builder-1's inbox as (send-[0-9a-f]+)`)

// Through the binary against the fake tmux: a note sent to a
// stopped builder stays held, and its sender is told so in the held line;
// status lists the note by its id with its sender and age; and once start
// delivers it, status lists it no more.
//
// What it costs when this fails: a sender is told nothing of a note that
// waits for a start and sends it again round the cap, or status shows a
// note held that was delivered.
func TestAHeldNoteIsToldAndListedUntilDelivered(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	onDemand := strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)
	if err := os.WriteFile(roster, []byte(onDemand), 0o600); err != nil {
		t.Fatal(err)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	defer done()
	if r := run("agent", "stop", "builder-1", "--apply", "--wait", "20s"); r.Code != 0 {
		t.Fatalf("stop: exit %d:\n%s", r.Code, r.Out())
	}

	r := run("agent", "send", "builder-1", "ticket 43", "--apply")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "held: builder-1 is stopped, delivered on its next start") {
		t.Fatalf("a send to a stopped builder-1: exit %d, want refused and the held line:\n%s", r.Code, r.Out())
	}
	m := heldID.FindStringSubmatch(r.Out())
	if m == nil {
		t.Fatalf("send posted no note:\n%s", r.Out())
	}
	if r := run("fleet", "show"); r.Code != 0 || !regexp.MustCompile(`held: `+m[1]+` from \S+, held (under a minute|\d+m)`).MatchString(r.Out()) {
		t.Errorf("status does not list the held note %s with its age: exit %d:\n%s", m[1], r.Code, r.Out())
	}

	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); !strings.Contains(c, "ticket 43") {
		t.Fatalf("the start did not carry the held note:\n%s", c)
	}
	if r := run("fleet", "show"); r.Code != 0 || strings.Contains(r.Out(), m[1]) {
		t.Errorf("status still lists the delivered note %s: exit %d:\n%s", m[1], r.Code, r.Out())
	}
}
