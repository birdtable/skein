package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	testkit "github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// fake points SKEIN_CODEX at skein's codex stand-in, which prints the
// version, the login status and the recorded run in testdata/stream.jsonl.
func fake(t *testing.T) string {
	t.Helper()
	p := standin.Place(t, isolate.TempDir(t), "codex")
	t.Setenv(ProgramVar, p)
	t.Setenv("FAKE_CODEX_LOGIN", "")
	t.Setenv("FAKE_CODEX_STREAM", recorded(t))
	return p
}

// recorded is the recorded run's file, by its full path.
func recorded(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("testdata", "stream.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Under go test the adapter runs only the codex SKEIN_CODEX names: unset, a
// call is refused with words that name the variable, whatever codex the
// PATH holds; set, the fake answers the version and the login status in the
// home it is given, and a call that would start a session is refused before
// any process runs.
//
// What it costs when this fails: a test runs the machine's own codex, with
// its login and its sessions, and a test run spends a person's account.
func TestFakeOnly(t *testing.T) {
	ctx := context.Background()
	t.Setenv(ProgramVar, "")
	_, err := Exec(ctx, Call{Args: []string{"--version"}})
	if !errors.Is(err, ErrInTest) || !strings.Contains(err.Error(), ProgramVar) {
		t.Fatalf("SKEIN_CODEX unset: %v, want the refusal that names %s", err, ProgramVar)
	}

	fake(t)
	log := filepath.Join(t.TempDir(), "calls")
	t.Setenv("FAKE_CODEX_LOG", log)
	home := t.TempDir()
	out, err := Exec(ctx, Call{Args: []string{"--version"}, Home: home})
	if err != nil || strings.TrimSpace(string(out)) != "codex-cli 0.46.0" {
		t.Errorf("--version: %q, %v", out, err)
	}
	out, err = Exec(ctx, Call{Args: []string{"login", "status"}, Home: home})
	if err != nil || !strings.Contains(string(out), "Logged in using ChatGPT") {
		t.Errorf("login status: %q, %v", out, err)
	}
	if err := os.WriteFile(filepath.Join(home, "fake-login"), []byte("none"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Exec(ctx, Call{Args: []string{"login", "status"}, Home: home}); err == nil || !strings.Contains(err.Error(), "exit status 1") {
		t.Errorf("logged out: %v, want exit status 1", err)
	}
	for _, args := range [][]string{{"exec", "--json", "hi"}, {"exec", "--json", "resume", "x", "hi"}, {"login"}, {"logout"}, {}} {
		if _, err := Exec(ctx, Call{Args: args, Home: home}); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%v: %v, want ErrNotAllowed", args, err)
		}
	}
	calls, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if want := home + " --version\n" + home + " login status\n" + home + " login status\n"; string(calls) != want {
		t.Errorf("the fake saw:\n%s\nwant:\n%s", calls, want)
	}
	t.Setenv(ProgramVar, "fake/codex")
	if _, err := Exec(ctx, Call{Args: []string{"--version"}}); err == nil || !strings.Contains(err.Error(), "not an absolute path") {
		t.Errorf("a relative SKEIN_CODEX: %v", err)
	}
}

// The fake's recorded run is Codex's headless JSON stream: one event a
// line, a thread started, a turn completed with its usage. A resume names
// the thread it was given; any other call is refused.
//
// What it costs when this fails: the tests that read a Codex run read a
// stream Codex never prints, and pass against the fixture alone.
func TestTheFakeRecordsARunAndAResume(t *testing.T) {
	t.Parallel()
	p := standin.Place(t, isolate.TempDir(t), "codex")
	run := func(args ...string) ([]byte, error) {
		c := exec.CommandContext(t.Context(), p, args...) //nolint:gosec // the test's own fake, by its fixed path
		c.Env = append(testkit.Clean(os.Environ()), appdirs.HomeVar+"="+t.TempDir(), "FAKE_CODEX_STREAM="+recorded(t))
		return c.Output()
	}
	threads := func(out []byte) []string {
		var ids []string
		var types []string
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			var e struct {
				Type     string `json:"type"`
				ThreadID string `json:"thread_id"`
			}
			if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
				t.Fatalf("not a JSON line: %q: %v", sc.Text(), err)
			}
			types = append(types, e.Type)
			if e.ThreadID != "" {
				ids = append(ids, e.ThreadID)
			}
		}
		if len(types) < 2 || types[0] != "thread.started" || types[len(types)-1] != "turn.completed" {
			t.Errorf("events %v: want thread.started first and turn.completed last", types)
		}
		return ids
	}
	out, err := run("exec", "--json", "what is acme?")
	if err != nil {
		t.Fatal(err)
	}
	if ids := threads(out); len(ids) != 1 || ids[0] != "0199a213-81c0-7800-8aa1-bbab2a035a53" {
		t.Errorf("a run's thread: %v", ids)
	}
	out, err = run("exec", "--json", "resume", "0199a213-0000-7000-8000-000000000001", "go on")
	if err != nil {
		t.Fatal(err)
	}
	if ids := threads(out); len(ids) != 1 || ids[0] != "0199a213-0000-7000-8000-000000000001" {
		t.Errorf("a resume's thread: %v", ids)
	}
	if _, err := run("exec", "hi"); err == nil {
		t.Error("exec without --json was answered")
	}
}
