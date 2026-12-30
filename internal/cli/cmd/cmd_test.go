package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Check is check of the formation file at path and every config file
// beside it, as root's check runs it, under a root context of its own.
func Check(path string) int {
	d, _ := testDirs() // unread, the check says what it could not read
	return CheckWith(context.Background(), d, CheckOptions{File: path})
}

// capture is what f prints on stdout, and on stderr after it.
func capture(t *testing.T, f func() int) (string, int) {
	t.Helper()
	return captureThen(t, "", nil, f)
}

// captureThen is capture, which calls then once, while f still runs, as soon
// as a line f printed holds mark.
func captureThen(t *testing.T, mark string, then func(), f func() int) (string, int) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	so, se := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	done := make(chan string, 1)
	go func() {
		var b strings.Builder
		lines := bufio.NewReader(r)
		for {
			line, err := lines.ReadString('\n')
			b.WriteString(line)
			if then != nil && strings.Contains(line, mark) {
				then()
				then = nil
			}
			if err != nil {
				break
			}
		}
		done <- b.String()
	}()
	code := f()
	os.Stdout, os.Stderr = so, se
	_ = w.Close()
	return <-done, code
}

// dryRun sets the session's dry run to on for t, and puts it back after.
func dryRun(t testing.TB, on bool) {
	t.Helper()
	was := con.DryRun()
	t.Cleanup(func() { con.SetDryRun(was) })
	con.SetDryRun(on)
}

func swap[T any](t testing.TB, p *T, v T) {
	t.Helper()
	was := *p
	t.Cleanup(func() { *p = was })
	*p = v
}

func says(t *testing.T, what, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("%s lacks %q:\n%s", what, want, out)
		}
	}
}

// A command not built refuses, exit 1, and says so: it never looks like
// it did something.
//
// What it costs when this fails: a command that is not built exits 0 and looks as if it did something (R1).
func TestACommandNotBuiltRefuses(t *testing.T) {
	out, code := capture(t, func() int { return NotBuilt("agent start") })
	if code != 1 {
		t.Errorf("exit %d", code)
	}
	says(t, "start", out, "refused", "skein agent start is not built")
}

// init writes nothing in a dry run (R1), writes a starter that passes its own
// check, and refuses to write over a skein.toml that is there.
//
// What it costs when this fails: a dry init writes or registers (R1), init writes a starter its own check refuses, or overwrites a skein.toml.
func TestInitWritesNothingInADryRunAndNeverOverAnother(t *testing.T) { //nolint:paralleltest // serial: it sets con.DryRun()
	freshMachine(t)
	dir := t.TempDir()
	o := InitOptions{Dir: dir, Project: "tidy", Pin: "0.1", Now: time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)}

	dryRun(t, true)
	out, code := capture(t, func() int { return Init(t.Context(), o) })
	says(t, "init", out, "would write", "skein.toml", filepath.FromSlash("docs/runs/2026-10-21.md"), "plugin.json", "would register   tidy", "dry run, nothing written")
	if _, ok, err := registry.Lookup(envDirs(t), "tidy"); ok || err != nil {
		t.Errorf("a dry run registered tidy: %v, %v", ok, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "skein.toml")); code != 0 || err == nil {
		t.Fatalf("a dry run wrote, or failed (exit %d):\n%s", code, out)
	}

	con.SetDryRun(false)
	out, code = capture(t, func() int { return Init(t.Context(), o) })
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	f, err := rostertree.LoadRoster(envDirs(t), filepath.Join(dir, "skein.toml"))
	if err != nil {
		t.Fatalf("what init wrote does not load: %v", err)
	}
	if f.Project != "tidy" || f.Agents[0].Repo != "me/tidy" {
		t.Errorf("%+v", f)
	}
	if _, err := os.Stat(filepath.Join(dir, "docs", "runs", "2026-10-21.md")); err != nil {
		t.Error(err)
	}

	if e, ok, err := registry.Lookup(envDirs(t), "tidy"); !ok || err != nil || e.File != rosterPath(f) {
		t.Errorf("init registered %+v, %v, %v", e, ok, err)
	}
	if plugin, err := pluginDir(envDirs(t)); err != nil {
		t.Error(err)
	} else if _, err := os.Stat(filepath.Join(plugin, "hooks", "hooks.json")); err != nil {
		t.Errorf("init wrote no plugin: %v", err)
	}
	other := t.TempDir()
	out, code = capture(t, func() int { return Init(t.Context(), InitOptions{Dir: other, Project: "tidy", Pin: "0.1"}) })
	if es, _ := os.ReadDir(other); code != 1 || len(es) != 0 {
		t.Errorf("a name another fleet has: exit %d, wrote %v", code, es)
	}
	says(t, "init of a taken name", out, "refused", "a fleet called tidy is registered already")

	before, _ := os.ReadFile(filepath.Join(dir, "skein.toml"))
	out, code = capture(t, func() int { return Init(t.Context(), InitOptions{Dir: dir, Project: "other", Pin: "0.1"}) })
	after, _ := os.ReadFile(filepath.Join(dir, "skein.toml"))
	if code != 1 || string(before) != string(after) {
		t.Errorf("init wrote over skein.toml (exit %d):\n%s", code, out)
	}
	says(t, "init again", out, "refused", "is there already")
}

// What it costs when this fails: check says ok for a roster with a problem, or names only the first problem.
func TestRosterSaysTheShapeOrEveryProblem(t *testing.T) {
	out, code := capture(t, func() int { return Check("../../app/rostertree/testdata/acme.toml") })
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	says(t, "roster", out, "ok  3 agents, 2 teams, 2 kinds, depth 3")

	bad := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(bad, []byte("launcher = \"screen\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = capture(t, func() int { return Check(bad) })
	if code != ending.Code(ending.Failed) {
		t.Errorf("exit %d", code)
	}
	says(t, "roster", out, "is not set", "cap is 0", "launcher \"screen\"")
}

// status matches each record to its agent, never by
// the folder's name. The hub runs in its own folder under the project's home;
// the shop's lead in a Superset-style folder named by its branch, found by
// its binding; another project's builder-2, in a folder of the same name,
// goes to others. A record that could not be read leaves the agents it may
// be unknown, never idle (R5), and a dead pid is left out. It fails against
// the scaffold, which matched by basename.
//
// What it costs when this fails: status shows an agent idle or running from the wrong record, or reads an unread record as idle (R5).
func TestStatusReadsClaudesOwnRecords(t *testing.T) {
	// The list cannot be read here, so the records answer, next in R5's order.
	t.Setenv("FAKE_CLAUDE_MODE", "fail")
	home := t.TempDir()
	data := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	sessions := filepath.Join(home, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(sessions, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// outside every folder of the project, and absolute on every system
	elsewhere := isolate.TempDir(t)
	at := func(names ...string) string { return js(filepath.Join(append([]string{elsewhere}, names...)...)) }
	hub := filepath.Join(envDirs(t).Data, "acme", "agents", "hub")
	if err := os.MkdirAll(hub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "shop-lead", SessionID: "s-lead"}); err != nil {
		t.Fatal(err)
	}
	write("101.json", `{"pid":101,"cwd":`+js(hub)+`,"sessionId":"s-hub","status":"busy","procStart":"a"}`)
	write("102.json", `{"pid":102,"cwd":`+at("superset", "acme", "ticket-7")+`,"sessionId":"s-lead","status":"idle","procStart":"b"}`)
	write("103.json", `{"pid":103,"cwd":`+at("other", "notes")+`,"status":"waiting","procStart":"c"}`)
	write("104.json", `{"pid":104,"cwd":"/w/acme/builder-2",`)
	write("105.json", `{"pid":105,"cwd":`+at("other", "gone")+`,"status":"busy","procStart":"old"}`)
	write("106.json", `{"pid":106,"cwd":`+js(filepath.Join(envDirs(t).Data, "other", "agents", "builder-2"))+`,"sessionId":"s-o","status":"busy","procStart":"d"}`)
	swap(t, &proc.StartOf, func(pid int) (string, error) {
		return map[int]string{101: "a", 102: "b", 103: "c", 105: "new", 106: "d"}[pid], nil
	})

	out, code := capture(t, func() int {
		return Status(envDirs(t), StatusOptions{File: "../../app/rostertree/testdata/acme.toml", JSON: true})
	})
	if code != ending.Code(ending.Failed) {
		t.Fatalf("exit %d, and the list was not read (want 69):\n%s", code, out)
	}
	var r StatusReport
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	got := map[string]string{}
	for _, a := range r.Agents {
		got[a.Name] = a.State
		if a.Context != nil {
			t.Errorf("%s: context %d, and nothing reads it", a.Name, *a.Context)
		}
	}
	want := map[string]string{"hub": "working", "shop-lead": "idle", "builder-2": "unknown"}
	if why := r.Agents[2].Why; !strings.Contains(why, "1 session record here could not be read") {
		t.Errorf("builder-2's unknown should name the record that could not be read: %q", why)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s is %q, want %q", k, got[k], v)
		}
	}
	var pids []int
	for _, o := range r.Others {
		pids = append(pids, o.PID)
	}
	// Only a session in the project's folders is here. 103 works
	// outside them and 106 is another project's builder-2: both are counted
	// elsewhere. 104's folder can't be read, so it stays here (R5).
	if !slices.Equal(pids, []int{104}) || r.Elsewhere != 2 {
		t.Errorf("others, with the dead pid 105 left out and 103 and 106 elsewhere: %+v, %d elsewhere", r.Others, r.Elsewhere)
	}

	out, _ = capture(t, func() int {
		return Status(envDirs(t), StatusOptions{File: "../../app/rostertree/testdata/acme.toml", Tree: true})
	})
	says(t, "status --tree", out, "operator", "`- hub", "`- builder-2", "may be this agent's", "1 session here that skein did not start",
		"2 other sessions on this machine, outside the fleet's folders")

	bindings.Of(envDirs(t).State).Break(errors.New("the binding's row could not be read"))
	out, _ = capture(t, func() int {
		return Status(envDirs(t), StatusOptions{File: "../../app/rostertree/testdata/acme.toml", JSON: true})
	})
	says(t, "a broken binding", out, `"why": "its binding could not be read`)
}

// The hook prints nothing and exits 0: a failing start hook
// must never stop an agent from working.
//
// What it costs when this fails: a hook with nothing to read prints or exits non-zero, and a session stops on it (R9).
func TestTheHookNeverStopsASession(t *testing.T) {
	out, code := capture(t, func() int { return Hook("claude", "SessionStart", "") })
	if code != 0 || out != "" {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// Claude's SessionStart records what binds the agent, which the Engine keeps
// as it takes the start in (takeIn here): the session id, the transcript,
// the cwd and $CLAUDE_PID, for a session skein started. One without
// SKEIN_PROJECT and SKEIN_AGENT is not skein's and is left alone, and a
// payload that cannot be read still exits 0 and prints nothing (R9).
//
// What it costs when this fails: a /clear's new session id is missed and
// the agent is matched to nothing, or a broken payload stops a session.
func TestSessionStartBindsTheSessionToItsAgent(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	swap(t, &hookNow, func() time.Time { return time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC) })
	payload := `{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","transcript_path":"/h/.claude/projects/x/0f1e.jsonl","cwd":"/w/acme/hub","source":"clear"}`

	t.Setenv("SKEIN_PROJECT", "")
	t.Setenv("SKEIN_AGENT", "")
	swap[io.Reader](t, &hookIn, strings.NewReader(payload))
	if out, code := capture(t, func() int { return Hook("claude", "SessionStart", "") }); code != 0 || out != "" {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	takeIn(t)
	if _, err := bound.Read(t.Context(), envDirs(t), "acme", "hub"); !errors.Is(err, state.ErrNoBinding) {
		t.Fatalf("a session skein did not start was bound: %v", err)
	}

	t.Setenv("SKEIN_PROJECT", "acme")
	t.Setenv("SKEIN_AGENT", "hub")
	t.Setenv("CLAUDE_PID", strconv.Itoa(os.Getpid()))
	hookIn = strings.NewReader(payload)
	if out, code := capture(t, func() int { return Hook("claude", "SessionStart", "") }); code != 0 || !strings.Contains(out, "SKEIN_ROSTER") { // no roster was handed to it, which it says
		t.Fatalf("exit %d:\n%s", code, out)
	}
	takeIn(t)
	b, err := bound.Read(t.Context(), envDirs(t), "acme", "hub")
	if err != nil || b.SessionID != "0f1e2d3c-4b5a-4968-8776-655443322110" || b.Source != "clear" || b.Cwd != "/w/acme/hub" ||
		b.PID == nil || *b.PID != os.Getpid() || b.PIDStart == "" {
		t.Errorf("%+v %v", b, err)
	}

	t.Setenv("CLAUDE_PID", "")
	hookIn = strings.NewReader("{not json")
	if out, code := capture(t, func() int { return Hook("claude", "SessionStart", "") }); code != 0 || out != "" {
		t.Errorf("a broken payload: exit %d:\n%s", code, out)
	}
	takeIn(t)
	if b, _ := bound.Read(t.Context(), envDirs(t), "acme", "hub"); b.Source != "clear" {
		t.Error("a broken payload replaced the binding")
	}
}

// takeIn takes in the events the hook kept for the Engine, as the Engine's
// writer does: each session's start keeps its agent's binding by the hook's
// rules.
func takeIn(t *testing.T) {
	t.Helper()
	d := envDirs(t)
	err := unsent.TakeIn(d.State, func(e spec.SpoolEvent, _ []byte) error {
		old, err := bound.Read(t.Context(), d, e.Project, e.Agent)
		if b, put, _ := hooks.BindAtStart(e, old, err, proc.Alive); put {
			return bound.Write(t.Context(), d, b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The hook as root: a closed guard in a session skein started denies
// with R6's reason, and the recording entry and a session skein did not
// start are left as a hook leaves what it cannot read: exit 0, nothing said.
//
// What it costs when this fails: a fleet run as root pushes through the
// gate, or a root session's hook breaks a turn it only records.
func TestTheHookUnderRoot(t *testing.T) {
	swap(t, &Root, func() bool { return true })
	t.Setenv("SKEIN_PROJECT", "acme")
	t.Setenv("SKEIN_AGENT", "builder")
	out, code := capture(t, func() int { return Hook("claude", "PreToolUse", "gate") })
	if code != 0 || !strings.Contains(out, `"permissionDecision":"deny"`) || !strings.Contains(out, "never runs as root (R6)") {
		t.Errorf("the gate as root: %d %s", code, out)
	}
	for _, guard := range []string{""} {
		if out, code := capture(t, func() int { return Hook("claude", "SessionStart", guard) }); code != 0 || out != "" {
			t.Errorf("the recording hook as root: %d %q", code, out)
		}
	}
	t.Setenv("SKEIN_AGENT", "")
	if out, code := capture(t, func() int { return Hook("claude", "PreToolUse", "gate") }); code != 0 || out != "" {
		t.Errorf("the gate as root, outside a skein session: %d %q", code, out)
	}
	swap(t, &Root, func() bool { return false })
	if code := RefuseRoot(); code != 0 {
		t.Errorf("a user is refused: %d", code)
	}
}
