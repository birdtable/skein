package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #158, through the binary against the fake tmux: a note over the limit is
// refused, --apply or not, with the way past it on stderr and nothing done;
// --body-file keeps the whole text beside the agent's inbox and sends a
// pointer to it, which the woken start carries, from the file its dry run
// named (#299).
//
// What it costs when this fails: a lead's long brief is refused with no way
// out named, its "error:" line filtered away, and the agent never told; or a
// long note is cut off at 1000 characters and its end lost.
func TestALongNoteIsSentAsAPointerToItsFile(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	if err := os.WriteFile(roster, []byte(strings.Replace(string(b), `repo = "me/tidy" }`, `repo = "me/tidy", start = "on-demand" }`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	brief := "The view's desktop layout, ticket 156\n" + strings.Repeat("Every panel uses the width. ", 47) + "The end of the brief."
	if n := len([]rune(brief)); n <= 1000 {
		t.Fatalf("the brief is %d characters", n)
	}
	for _, args := range [][]string{{"agent", "send", "builder-1", brief, "--dry-run"}, {"agent", "send", "builder-1", brief, "--apply"}} {
		r := run(args...)
		if r.Code == 0 || !strings.Contains(r.Stderr, "error: the note is") || !strings.Contains(r.Stderr, "--body-file <file>") || strings.Contains(r.Out(), "done") {
			t.Errorf("%v: exit %d:\n--- stdout\n%s--- stderr\n%s", args[len(args)-1], r.Code, r.Stdout, r.Stderr)
		}
	}
	notes := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "builder-1", "notes")
	if c := calls(t, env); strings.Contains(c, "new-session") {
		t.Fatalf("a refused send started something:\n%s", c)
	}
	file := filepath.Join(dir, "brief.md")
	if err := os.WriteFile(file, []byte(brief), 0o600); err != nil {
		t.Fatal(err)
	}
	r := run("agent", "send", "builder-1", "--body-file", file, "--dry-run")
	if r.Code != 0 || !strings.Contains(r.Out(), "would keep the note's") {
		t.Fatalf("a dry --body-file: exit %d:\n%s", r.Code, r.Out())
	}
	_, named, _ := strings.Cut(r.Out(), "characters in ")
	named, _, _ = strings.Cut(named, "\n")
	if _, err := os.Stat(notes); err == nil {
		t.Fatal("a dry send kept the note")
	}
	if r := run("agent", "send", "builder-1", "--body-file", file, "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("send --body-file --apply: exit %d:\n%s", r.Code, r.Out())
	}
	kept, _ := filepath.Glob(filepath.Join(notes, "*.md"))
	if len(kept) != 1 {
		t.Fatalf("kept %v", kept)
	}
	// R1: the apply keeps the note where its dry run said it would (#299)
	if kept[0] != strings.TrimSpace(named) {
		t.Errorf("the dry run named %q, and the apply kept %q", named, kept[0])
	}
	if got, _ := os.ReadFile(kept[0]); string(got) != brief {
		t.Errorf("the kept note is not the brief:\n%s", got)
	}
	if c := calls(t, env); !strings.Contains(c, "The view's desktop layout, ticket 156") || !strings.Contains(c, kept[0]) || strings.Contains(c, "The end of the brief.") {
		t.Errorf("the woken start does not carry the pointer, or carries the whole brief:\n%s", c)
	}
}
