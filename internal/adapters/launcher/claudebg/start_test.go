package claudebg

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A start runs claude --bg in the command's folder with its environment,
// without the session id --bg ignores; the handle's key is the short id
// claude printed, its state the full session id from claude's list; and
// the record that makes the session skein's is kept under its project.
//
// What it costs when this fails: an agent's session runs outside its
// worktree or without its binding, or runs with no record, so the next
// round reads it as a person's and starts the agent a second time.
func TestAStartRunsInItsFolderWithItsEnvironmentAndIsRecorded(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	dir := isolate.TempDir(t)
	got, err := h.Start(t.Context(), "acme", "builder-2", builder(dir))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(got.Key) || got.Launcher != Name || got.Agent != "builder-2" || got.Version != spec.HandleVersion {
		t.Fatalf("the handle %+v: want claude's, for builder-2, keyed by a short id", got)
	}
	var state struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(got.State, &state); err != nil || !strings.HasPrefix(state.SessionID, got.Key+"-") {
		t.Errorf("the handle's state %s, %v: want the session id that begins with %s", got.State, err, got.Key)
	}
	s := h.listed(t, got.Key)
	if !sameFolder(s.Cwd, dir) || s.Name != "acme_builder-2" {
		t.Errorf("the session runs in %s as %s, want %s as acme_builder-2", s.Cwd, s.Name, dir)
	}
	if env := "\n" + h.in(t, got.Key, "environ"); !strings.Contains(env, "\nSKEIN_AGENT=builder-2\n") || !strings.Contains(env, "\nSKEIN_PROJECT=acme\n") {
		t.Errorf("the session's environment lacks the command's:%s", env)
	}
	want := []string{"--bg --name=acme_builder-2 --model opus -- Pick up ticket 41.", "agents --json --all"}
	if ran := h.calls(t)[:2]; !slices.Equal(ran, want) {
		t.Errorf("claude was called as %q, want %q", ran, want)
	}
	b, err := os.ReadFile(filepath.Join(h.Records, "acme", recordsFolder, "builder-2.json"))
	var r record
	if err != nil || json.Unmarshal(b, &r) != nil || r.ID != got.Key || r.SessionID != state.SessionID || r.Project != "acme" || r.Launcher != Name {
		t.Errorf("the record %s, %v: want acme's builder-2 as session %s", b, err, got.Key)
	}
}

// Where claude --bg prints no line that names its session, the start finds
// it in claude's list: the newest live background session of the start's
// name in the start's folder. One of that name in another folder is not it,
// and with no name to look for the start fails and says what was printed.
//
// What it costs when this fails: a claude that words its line another way
// fails every start, or a start takes a person's session in another folder
// for the agent's.
func TestAStartThatPrintsNoIdIsFoundByItsNameAndFolder(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	dir := isolate.TempDir(t)
	h.plant(t, isolate.TempDir(t), "elsewhere", "acme_builder-2")
	h.plant(t, dir, "older", "acme_builder-2")
	h.mode(t, "mute")
	got, err := h.Start(t.Context(), "acme", "builder-2", builder(dir))
	if err != nil {
		t.Fatal(err)
	}
	if got.Key == "elsewhere" || got.Key == "older" || len(got.State) == 0 {
		t.Fatalf("the start was read as %+v, want the session it made, with its session id", got)
	}
	if s := h.listed(t, got.Key); !sameFolder(s.Cwd, dir) || s.PID <= 1 {
		t.Errorf("the handle names %+v, not a live session in %s", s, dir)
	}
	unnamed := builder(isolate.TempDir(t))
	unnamed.Argv = []string{Name, "--model", "opus"}
	_, err = h.Start(t.Context(), "acme", "builder-3", unnamed)
	if !errors.Is(err, errNoSession) || !strings.Contains(err.Error(), `it printed ""`) {
		t.Errorf("a start claude did not name, with no name to find it by: %v; want it failed, saying what was printed", err)
	}
	if _, err := os.Stat(filepath.Join(h.Records, "acme", recordsFolder, "builder-3.json")); !os.IsNotExist(err) {
		t.Errorf("a start that was not read left a record: %v", err)
	}
}

// A start claude refuses, as in a folder it does not trust, fails in
// claude's own words and leaves no record and no session.
//
// What it costs when this fails: a refused start reads as a started agent,
// which the plan then waits on for good.
func TestAStartClaudeRefusesFailsInClaudesWords(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	h.mode(t, "untrusted")
	_, err := h.Start(t.Context(), "acme", "builder-2", builder(isolate.TempDir(t)))
	if err == nil || !strings.Contains(err.Error(), "Workspace not trusted") {
		t.Fatalf("a start in an untrusted folder: %v, want claude's words", err)
	}
	h.mode(t, "")
	if hs, err := h.List(t.Context(), "acme"); err != nil || len(hs) != 0 {
		t.Errorf("after the refused start List holds %+v, %v", hs, err)
	}
	if rs, err := h.records(""); err != nil || len(rs) != 0 {
		t.Errorf("the refused start left a record: %+v, %v", rs, err)
	}
}

// Nothing starts where its record could not be kept: a launcher with no
// state folder, or a project or agent whose name is no file name, is
// refused before claude runs.
//
// What it costs when this fails: a session runs that no List will ever
// hold, and a name with a path in it writes a record outside skein's state.
func TestNothingStartsWhereNoRecordCouldBeKept(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	c := builder(isolate.TempDir(t))
	stateless := &Launcher{Run: Exec}
	if _, err := stateless.Start(t.Context(), "acme", "builder-2", c); !errors.Is(err, ErrNoRecords) {
		t.Errorf("a start with no state folder: %v, want ErrNoRecords", err)
	}
	for _, name := range [][2]string{{"../acme", "builder-2"}, {"acme", "../../builder-2"}, {"", "builder-2"}, {"acme", "Builder 2"}} {
		if _, err := h.Start(t.Context(), name[0], name[1], c); err == nil {
			t.Errorf("a start for project %q, agent %q ran", name[0], name[1])
		}
	}
	if ran := h.calls(t); len(ran) != 0 {
		t.Errorf("claude ran for a start that was refused: %q", ran)
	}
	if _, err := h.Start(t.Context(), "acme", "builder-2", c); err != nil {
		t.Errorf("the same start with a state folder and plain names: %v", err)
	}
}

// A session whose record cannot be written is stopped at once, and the
// start fails with the record's error: it ran for milliseconds and holds
// nothing to save.
//
// What it costs when this fails: a session skein started runs with no
// record, listed as a person's and left alone, with an agent's work in it.
func TestASessionWhoseRecordCannotBeKeptIsStopped(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	// a file where the project's records folder would be
	if err := os.MkdirAll(filepath.Join(h.Records, "acme"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.Records, "acme", recordsFolder), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := h.Start(t.Context(), "acme", "builder-2", builder(isolate.TempDir(t)))
	if err == nil || !strings.Contains(err.Error(), "keeping the record") {
		t.Fatalf("a start whose record cannot be written: %v", err)
	}
	ss, err := h.sessions(t.Context())
	if err != nil || len(ss) != 1 || len(live(ss)) != 0 {
		t.Errorf("claude's list after it: %+v, %v; want the one session, stopped", ss, err)
	}
}
