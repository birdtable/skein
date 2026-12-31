package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// adopt --closed binds an agent to a session that ended, found by its
// transcript in a folder the agent does not work in, and the agent's next
// start resumes it by that path: Claude finds a conversation by its folder,
// and by id only in the active home.
//
// What it costs when this fails: an agent moved to a new folder starts
// fresh, and its history stays in the old one.
func TestAdoptClosedResumesTheTranscriptByItsPath(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env[clitest.VarData], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder-1"))
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	const id = "0a1b2c3d-1111-4111-8111-111111111111"
	old := filepath.Join(env["CLAUDE_CONFIG_DIR"], "projects", "-old-folder", id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := run("agent", "import", id, "--as", "builder-1", "--closed", "--dry-run")
	if r.Code != 0 || !strings.Contains(r.Out(), "claude --resume "+old) || !strings.Contains(r.Out(), "the transcript is 3 B") || strings.Contains(r.Out(), "over 50") {
		t.Fatalf("the dry run: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "import", id, "--as", "builder-1", "--closed"); r.Code != 0 {
		t.Fatalf("adopt: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder-1"); r.Code != 0 {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}
	if c := calls(t, env); !strings.Contains(c, "--resume "+old) {
		t.Errorf("the start did not resume the transcript by its path:\n%s", c)
	}
}
