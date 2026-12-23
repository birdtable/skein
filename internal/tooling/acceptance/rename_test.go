package acceptance

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// T-289. rename through the binary: builder-2 becomes fixer-1 with its
// roster line, the reports_to that names it, its agents/ files, its state
// folder and the notes held for it. A dry run writes nothing (R1), check
// and plan are green after, and a name in use is refused.
//
// What it costs when this fails: a renamed agent is half renamed, and
// start looks for a session and a config under a name that is gone.
func TestRenameMovesTheAgentAndEverythingThatNamesIt(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	origin(t, env, "me/acme")
	run("fleet", "init", "--name", "acme", "--repo", "me/acme", "--apply")
	for _, args := range [][]string{
		{"agent", "add", "builder-2", "--kind", "builder", "--apply"},
		{"agent", "add", "e2e", "--kind", "e2e", "--reports-to", "builder-2", "--apply"},
	} {
		if r := run(args...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	roster, files, oldState := seedRename(t, dir, env)
	was, _ := os.ReadFile(roster)
	r := run("agent", "rename", "builder-2", "fixer-1")
	if r.Code != 0 || !strings.Contains(r.Out(), "dry run, nothing written") || !strings.Contains(r.Out(), "builder-2 to fixer-1 in skein.toml") {
		t.Fatalf("dry run: exit %d:\n%s", r.Code, r.Out())
	}
	if now, _ := os.ReadFile(roster); string(now) != string(was) {
		t.Error("a dry run wrote the roster")
	}
	for _, p := range append(files, filepath.Join(oldState, "wake")) {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("a dry run moved %s", p)
		}
	}
	if !strings.Contains(enginetest.Inbox(t, env, "acme", "builder-2"), heldForRename) {
		t.Error("a dry run moved the note held for builder-2")
	}

	refusedRenames(t, run)
	if r := run("agent", "rename", "builder-2", "fixer-1", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "builder-2 is now fixer-1") {
		t.Fatalf("apply: exit %d:\n%s", r.Code, r.Out())
	}
	renamed(t, run, roster, files, env)
}

// origin gives the case its own remote for repo: github.com is rewritten
// to a folder of the case's, where repo is an empty bare repository, so
// plan's reading of the roster repo's access answers yes, on no network
// and no login, whatever the seat's git config or temp folder says.
func origin(t *testing.T, env map[string]string, repo string) {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, filepath.FromSlash(repo))
	for _, d := range []string{"objects", "refs/heads", "refs/tags"} {
		if err := os.MkdirAll(filepath.Join(bare, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{"HEAD": "ref: refs/heads/main\n", "config": "[core]\n\trepositoryformatversion = 0\n\tbare = true\n"} {
		if err := os.WriteFile(filepath.Join(bare, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env["GIT_CONFIG_COUNT"], env["GIT_CONFIG_KEY_0"], env["GIT_CONFIG_VALUE_0"] = "1", "url."+root+"/.insteadOf", "https://github.com/"
}

// seedRename gives builder-2 the files and the state folder a started
// agent has, and returns the roster, the agents/ files and the state folder.
func seedRename(t *testing.T, dir string, env map[string]string) (roster string, files []string, oldState string) {
	t.Helper()
	roster = filepath.Join(dir, "skein.toml")
	files = []string{filepath.Join(dir, "agents", "builder-2.md"), filepath.Join(dir, "agents", "builder-2.toml")}
	if err := os.MkdirAll(filepath.Join(dir, "agents"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("# builder-2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldState = filepath.Join(env["XDG_STATE_HOME"], "skein", "acme", "agents", "builder-2")
	if err := os.MkdirAll(oldState, 0o700); err != nil {
		t.Fatal(err)
	}
	enginetest.Bind(t, env, spec.Binding{Project: "acme", Agent: "builder-2", SessionID: "0c3e1d52-aaaa-bbbb-cccc-000000000001",
		At: time.Date(2026, 10, 24, 8, 0, 0, 0, time.UTC)})
	if err := os.WriteFile(filepath.Join(oldState, "wake"), []byte(".\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	enginetest.Hold(t, env, "acme", "builder-2", spec.HeldNote{ID: "send-4e4a0001", At: time.Now().UTC(), From: "hub", Text: "take #7"})

	return roster, files, oldState
}

// refusedRenames are the lines rename turns away with a usage exit.
func refusedRenames(t *testing.T, run func(args ...string) clitest.Result) {
	t.Helper()
	if r := run("agent", "rename", "builder-2", "e2e", "--apply"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "e2e is an agent") {
		t.Errorf("a name in use: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "rename", "builder-2", "Fixer 1", "--apply"); r.Code != ending.Code(ending.Usage) {
		t.Errorf("a name that is not one: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "rename", "nobody", "fixer-1", "--apply"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "nobody is not an agent") {
		t.Errorf("an agent not there: exit %d:\n%s", r.Code, r.Out())
	}
}

// heldForRename is the note seedRename holds for builder-2, as the inbox
// lists it.
const heldForRename = `"id":"send-4e4a0001"`

// oldName is builder-2 as plan prints an agent's name, set off by spaces.
var oldName = regexp.MustCompile(`(?m)(^|\s)builder-2(\s|$)`)

// renamed holds what the rename left: the roster, the files, the state
// folder, and a check and a plan that read the new name.
func renamed(t *testing.T, run func(args ...string) clitest.Result, roster string, files []string, env map[string]string) {
	t.Helper()
	oldState := filepath.Join(env["XDG_STATE_HOME"], "skein", "acme", "agents", "builder-2")
	after, _ := os.ReadFile(roster)
	if strings.Contains(string(after), "builder-2") || !strings.Contains(string(after), "fixer-1") || !strings.Contains(string(after), `reports_to = "fixer-1"`) {
		t.Errorf("the roster after:\n%s", after)
	}
	for _, f := range files {
		// the file's own name: the folder may hold the word, as an agent
		// named team-builder-2 has it in its TMPDIR
		moved := filepath.Join(filepath.Dir(f), strings.Replace(filepath.Base(f), "builder-2", "fixer-1", 1))
		if _, err := os.Stat(f); err == nil {
			t.Errorf("%s stayed", f)
		}
		if _, err := os.Stat(moved); err != nil {
			t.Errorf("%s did not move", f)
		}
	}
	newState := filepath.Join(env["XDG_STATE_HOME"], "skein", "acme", "agents", "fixer-1")
	if b, ok := enginetest.Bound(t, env, "acme", "fixer-1"); !ok || b.Agent != "fixer-1" || !strings.HasPrefix(b.SessionID, "0c3e1d52") {
		t.Errorf("the binding after: %+v %v", b, ok)
	}
	if b, ok := enginetest.Bound(t, env, "acme", "builder-2"); ok {
		t.Errorf("the old name is still bound: %+v", b)
	}
	if _, err := os.Stat(filepath.Join(newState, "wake")); err != nil {
		t.Error("the wake file did not follow")
	}
	if !strings.Contains(enginetest.Inbox(t, env, "acme", "fixer-1"), heldForRename) || enginetest.Inbox(t, env, "acme", "builder-2") != "" {
		t.Errorf("the held note did not follow: fixer-1 holds %q, builder-2 %q",
			enginetest.Inbox(t, env, "acme", "fixer-1"), enginetest.Inbox(t, env, "acme", "builder-2"))
	}
	if _, err := os.Stat(oldState); err == nil {
		t.Error("the old state folder stayed")
	}
	if r := run("fleet", "check"); r.Code != 0 {
		t.Errorf("check after the rename: exit %d:\n%s", r.Code, r.Out())
	}
	// plan ends failed when it has something to start, and that is no fault. The
	// old name is looked for as a name, not inside a path that holds it.
	if r := run("fleet", "start", "-n"); (r.Code != 0 && r.Code != ending.Code(ending.Failed)) || !strings.Contains(r.Out(), "fixer-1") || oldName.MatchString(r.Out()) {
		t.Errorf("plan after the rename: exit %d:\n%s", r.Code, r.Out())
	}
}

// A worktree with a file that is not committed is not renamed, and the
// refusal names the file (R3), the same as remove's.
//
// What it costs when this fails: a rename moves a folder out from under
// work that was never saved.
func TestRenameRefusesAWorktreeWithUnsavedWork(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	run("fleet", "init", "--name", "acme", "--repo", "me/acme", "--apply")
	run("agent", "add", "builder-2", "--kind", "builder", "--apply")
	wt := filepath.Join(env["XDG_DATA_HOME"], "skein", "acme", "agents", "builder-2")
	gitDir(t, wt)
	if err := os.WriteFile(filepath.Join(wt, "notes.txt"), []byte("not saved"), 0o600); err != nil {
		t.Fatal(err)
	}
	was, _ := os.ReadFile(filepath.Join(dir, "skein.toml"))
	for _, args := range [][]string{{"agent", "rename", "builder-2", "fixer-1"}, {"agent", "rename", "builder-2", "fixer-1", "--apply"}} {
		r := run(args...)
		if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "1 path not committed: notes.txt") {
			t.Errorf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "skein.toml")); string(now) != string(was) {
		t.Error("a refused rename wrote the roster")
	}
	if _, err := os.Stat(wt); err != nil {
		t.Error("a refused rename moved the worktree")
	}
}
