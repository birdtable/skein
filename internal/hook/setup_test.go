package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A shell line that remakes a repo's setup outputs by hand (a refuse rule
// of its [repos."owner/name".setup]) is refused in a worktree whose
// outputs skein warm made: with the roster's why and when they were made
// while the inputs are unchanged, and naming skein warm once they changed.
// An agent that never ran skein warm, another command, and an input that
// can't be read go through (R9).
//
// What it costs when this fails: a seat reinstalls for inputs it already
// installed, once more after each gate (the night counted 83), or a seat
// is refused an install it needs.
func TestAReinstallOfUnchangedInputsIsRefusedWithTheRostersWhy(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	dir := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.CopyFS(dir, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	step := "\n[repos.\"acme/shop\".setup]\nrun = [\"make\", \"deps\"]\ninputs = [\"deps.lock\"]\noutputs = [\"vendor\"]\njob = \"build\"\nrefuse = [\"Bash(make deps*)\"]\nwhy = \"vendor is the warm install's clone\"\n"
	if err := os.WriteFile(roster, append(b, step...), 0o600); err != nil {
		t.Fatal(err)
	}
	wt := isolate.TempDir(t)
	for _, p := range []string{".git", "vendor"} {
		if err := os.Mkdir(filepath.Join(wt, p), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	lock := filepath.Join(wt, "deps.lock")
	if err := os.WriteFile(lock, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	var x *fixture
	var dirs *paths.Dirs // the first fixture's: each makes a state folder of its own
	said := func(cmd string) string {
		t.Helper()
		x = newFixture(t, "builder-2", "building")
		if dirs == nil {
			dirs = &x.d.Dirs
		}
		x.d.Dirs = *dirs
		x.d.Load = func(string) (*Project, error) {
			tr, err := config.Load(config.Paths{Roster: roster, Machine: "testdata/machine.toml"})
			if err != nil {
				return nil, err
			}
			return &Project{Tree: tr}, nil
		}
		x.run("PreToolUse", "", `{"session_id":"s1","cwd":`+quote(wt)+`,"hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":`+quote(cmd)+`}}`)
		return denied(t, x)
	}
	if got := said("make deps"); got != "" {
		t.Fatalf("an agent that never ran skein warm was refused: %q", got)
	}
	agentDir, err := x.d.Dirs.Agent("acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := warmed.Hash(wt, []string{"deps.lock"})
	if err != nil {
		t.Fatal(err)
	}
	made := time.Date(2026, 12, 12, 21, 30, 0, 0, time.UTC)
	if err := warmed.Write(warmed.RecordFile(agentDir, "acme/shop"), hash, made, wt, []string{"vendor"}); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"make deps", "cd sub && make deps -j4"} {
		got := said(line)
		for _, want := range []string{"vendor is the warm install's clone. vendor is current: made at 2026-12-12T21:30:00Z", "would make it again for nothing", "skein warm --again --apply"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q: refusal %q does not say %q", line, got, want)
			}
		}
	}
	if e := x.events[len(x.events)-1]; e.Str(keyGuard) != "setup" {
		t.Errorf("the refusal is not recorded as the setup guard's: %+v", e.Data)
	}
	if got := said("make test"); got != "" {
		t.Errorf("another command was refused: %q", got)
	}
	if err := os.WriteFile(lock, []byte("v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := said("make deps"); !strings.Contains(got, "was not made from the inputs deps.lock hold now") || !strings.Contains(got, "Run skein warm --apply") {
		t.Errorf("changed inputs: %q", got)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if got := said("make deps"); got != "" {
		t.Errorf("an input that can't be read was refused: %q", got)
	}
}
