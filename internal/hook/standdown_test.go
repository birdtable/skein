package hook

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/marks"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Through the hook: the stand-down request is a watcher, so the brief
// names it and FileChanged on it wakes its own session once, exit 2, and
// never another; a busy session's Stop is blocked once per request, never
// for one the wake told (#952), and never while it already continues for a
// stop hook. The heavy-job slot answers
// a Bash call through Deps.Jobs and nothing else, and its deny is recorded
// with its reason.
func TestTheStandDownWakesAndBlocksOnce(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	x.d.Watchers = append(x.d.Watchers, StandDown{Dirs: x.d.Dirs, Says: x.d.Says})
	r, err := marks.Ask(t.Context(), x.d.Dirs, "acme", "builder-2", marks.Request{Session: "s-1", By: "operator", Asked: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	path, _ := marks.Path(x.d.Dirs, "acme", "builder-2")
	if code := x.run(EvFileChanged, "", `{"session_id": "s-2", "file_path": `+strconv.Quote(path)+`}`); code != 0 {
		t.Error("another session was woken")
	}
	if code := x.run(EvFileChanged, "", `{"session_id": "s-1", "file_path": `+strconv.Quote(path)+`}`); code != 2 || !strings.Contains(x.err.String(), "stand down now") {
		t.Errorf("wake: %d %q", code, x.err.String())
	}
	if code := x.run(EvFileChanged, "", `{"session_id": "s-1", "file_path": `+strconv.Quote(path)+`}`); code != 0 {
		t.Error("woken twice")
	}
	if !marks.Delivered(x.d.Dirs, "acme", "builder-2", r) {
		t.Error("the wake did not mark the request told")
	}
	if x.run(EvStop, "", `{"session_id": "s-1"}`); x.out.Len() != 0 {
		t.Errorf("the wake told it, and the stop blocked too: %s", x.out.String())
	}
	// A new request, not woken, is told by the busy session's Stop.
	if err := marks.Clear(t.Context(), x.d.Dirs, "acme", "builder-2"); err != nil {
		t.Fatal(err)
	}
	if r, err = marks.Ask(t.Context(), x.d.Dirs, "acme", "builder-2", marks.Request{Session: "s-1", By: "operator", Asked: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if x.run(EvStop, "", `{"session_id": "s-1", "stop_hook_active": true}`); x.out.Len() != 0 {
		t.Errorf("blocked while continuing: %s", x.out.String())
	}
	if x.run(EvStop, "", `{"session_id": "s-1"}`); !strings.Contains(x.out.String(), `"decision":"block"`) {
		t.Errorf("no block: %s", x.out.String())
	}
	if x.run(EvStop, "", `{"session_id": "s-1"}`); x.out.Len() != 0 {
		t.Errorf("blocked twice: %s", x.out.String())
	}
	if !marks.Delivered(x.d.Dirs, "acme", "builder-2", r) || (StandDown{}).Name() != "standdown" {
		t.Error("not delivered")
	}
	// The job guard's deny is printed and recorded with its reason, which
	// names the wrapper: the report's "Guard refusals" showed a refusal with
	// nothing after it.
	x.d.Jobs = func(cmd string) ([]byte, bool) {
		return []byte(`{"hookSpecificOutput":{"permissionDecisionReason":"skein: ` + cmd + ` needs the slot. Run it as: skein job heavy-test -- ` + cmd + `"}}`), cmd == "npm test"
	}
	x.events = nil
	if x.run(EvPreToolUse, "", `{"tool_name": "Bash", "tool_input": {"command": "npm test"}}`); !strings.Contains(x.out.String(), "Run it as: skein job heavy-test -- npm test") {
		t.Errorf("job: %s", x.out.String())
	}
	var reason any
	for _, e := range x.events {
		if e.Kind == spec.SpoolGuardDecision && e.Data[keyGuard] == "job" {
			reason = e.Data["reason"]
		}
	}
	if r, _ := reason.(string); !strings.Contains(r, "Run it as: skein job heavy-test -- npm test") {
		t.Errorf("the job deny's recorded reason %v, events %v", reason, x.events)
	}
	if x.run(EvPreToolUse, "", `{"tool_name": "Bash", "tool_input": {"command": "ls"}}`); x.out.Len() != 0 {
		t.Errorf("ls: %s", x.out.String())
	}
}

// A hook handed no words for a stand-down tells nothing and leaves the
// request to be told: the wake and the Stop's block each pass, the request is
// not marked delivered, and the hook handed the runtime's words tells it once.
//
// What it costs when this fails: a session is told nothing, its request is
// marked told, and skein waits on a stand-down nobody heard.
func TestAHookWithNoWordsLeavesTheStandDownToBeTold(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	says := x.d.Says
	x.d.Says, x.d.Watchers = nil, []Watcher{StandDown{Dirs: x.d.Dirs}}
	r, err := marks.Ask(t.Context(), x.d.Dirs, "acme", "builder-2", marks.Request{Session: "s-1", By: "operator", Asked: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	path, _ := marks.Path(x.d.Dirs, "acme", "builder-2")
	wake := `{"session_id": "s-1", "file_path": ` + strconv.Quote(path) + `}`
	if code := x.run(EvFileChanged, "", wake); code != 0 {
		t.Errorf("woken with no words: %d %q", code, x.err.String())
	}
	if x.run(EvStop, "", `{"session_id": "s-1"}`); x.out.Len() != 0 {
		t.Errorf("blocked with no words: %s", x.out.String())
	}
	if marks.Delivered(x.d.Dirs, "acme", "builder-2", r) {
		t.Fatal("a request nobody was told is marked delivered")
	}
	x.d = x.d.Told(says)
	if code := x.run(EvFileChanged, "", wake); code != 2 || !strings.Contains(x.err.String(), says.StandDownWords()) {
		t.Errorf("the runtime's words: %d %q", code, x.err.String())
	}
}

// A stand-down request posts to the inbox, and the inbox's FileChanged
// wakes the session with the request as well: in the live trial Claude
// fired none for the request file of an idle session while the inbox
// beside it fired, and the stop waited out its time. It fails
// against the hook that asked only the changed file's watcher.
func TestTheInboxWakeCarriesAStandDown(t *testing.T) {
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	x := newFixture(t, "builder-2", "building")
	x.d.Watchers = []Watcher{&Inbox{Dirs: x.d.Dirs}, StandDown{Dirs: x.d.Dirs, Says: x.d.Says}}
	if _, err := marks.Ask(t.Context(), x.d.Dirs, "acme", "builder-2", marks.Request{Session: "s-1", By: "operator", Asked: time.Now()}); err != nil {
		t.Fatal(err)
	}
	box, _ := inbox.Path(x.d.Dirs, "acme", "builder-2")
	if b, err := os.ReadFile(box); err != nil || len(b) == 0 {
		t.Fatalf("the request touched no inbox: %v %q", err, b)
	}
	if n, err := inbox.Pending(x.d.Dirs, "acme", "builder-2"); err != nil || n != 0 {
		t.Errorf("the request held a note of its own: %d, %v", n, err)
	}
	if code := x.run(EvFileChanged, "", `{"session_id": "s-2", "file_path": `+strconv.Quote(box)+`}`); code != 0 {
		t.Errorf("another session of the agent was woken: %q", x.err.String())
	}
	if code := x.run(EvFileChanged, "", `{"session_id": "s-1", "file_path": `+strconv.Quote(box)+`}`); code != 2 || !strings.Contains(x.err.String(), "stand down now") {
		t.Errorf("the inbox's wake did not carry the stand-down: %d %q", code, x.err.String())
	}
	if code := x.run(EvFileChanged, "", `{"session_id": "s-1", "file_path": `+strconv.Quote(box)+`}`); code != 0 {
		t.Error("woken twice")
	}
	if code := x.run(EvFileChanged, "", `{"session_id": "s-1", "file_path": "/elsewhere"}`); code != 0 {
		t.Error("a file skein does not watch woke the session")
	}
}

// MachineJobs reads machine.toml's [jobs]: nothing without it, a deny for a
// command a job names.
func TestMachineJobsReadsMachineToml(t *testing.T) {
	cfg := t.TempDir()
	jobsFor := MachineJobs(paths.Dirs{Config: filepath.Join(cfg, "skein"), State: t.TempDir()})
	if _, ok := jobsFor("npm test"); ok {
		t.Error("no machine.toml, and a deny")
	}
	_ = os.MkdirAll(filepath.Join(cfg, "skein"), 0o700)
	_ = os.WriteFile(filepath.Join(cfg, "skein", "machine.toml"), []byte("[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm test *)\"]\n"), 0o600)
	if out, ok := jobsFor("npm test"); !ok || !strings.Contains(string(out), "job heavy-test -- npm test") {
		t.Errorf("%v %s", ok, out)
	}
	if _, ok := jobsFor("ls"); ok {
		t.Error("ls")
	}
}

// The hook says "stand down" only for a stop asked of the session and
// not yet answered. With no stop asked, turn after turn of stops, wakes and a
// bind say nothing; a request a stop refused over unsaved work is answered,
// and the session, left running, works on through every later stop untold.
// A telling names who asked and when, and leaves a guard.decision line with
// that cause; a new ask after the refusal is told again.
//
// What it costs when this fails: a lander mid-merge is told to stand down by
// a stop nobody asked, obeys, and leaves the landing half done (rules, 29 Nov).
func TestTheHookSaysStandDownOnlyForAStopAsked(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	x.d = x.d.Told(x.d.Says)
	path, _ := marks.Path(x.d.Dirs, "acme", "builder-2")
	turns := func(when string) {
		t.Helper()
		for range 3 {
			x.run(EvUserPromptSubmit, "", `{"session_id": "s-1", "prompt": "land it"}`)
			x.run(EvStop, "", `{"session_id": "s-1"}`)
			if strings.Contains(x.out.String(), "stand down") {
				t.Fatalf("%s: the Stop said stand down: %s", when, x.out.String())
			}
			x.run(EvFileChanged, "", `{"session_id": "s-1", "file_path": `+strconv.Quote(path)+`}`)
			x.run(EvSessionStart, WakeAtBind, `{"session_id": "s-1", "source": "resume"}`)
			if strings.Contains(x.err.String(), "stand down") {
				t.Fatalf("%s: a wake said stand down: %s", when, x.err.String())
			}
		}
	}
	turns("no stop asked")
	told := func() []map[string]any {
		var d []map[string]any
		for _, e := range x.events {
			if e.Kind == spec.SpoolGuardDecision && e.Data[keyGuard] == "standdown" {
				d = append(d, e.Data)
			}
		}
		return d
	}
	if n := len(told()); n != 0 {
		t.Fatalf("no stop asked, and %d tellings recorded", n)
	}
	asked := time.Date(2026, 11, 29, 17, 52, 0, 0, time.UTC)
	r, err := marks.Ask(t.Context(), x.d.Dirs, "acme", "builder-2", marks.Request{Session: "s-1", By: "hub", Asked: asked})
	if err != nil {
		t.Fatal(err)
	}
	if code := x.run(EvFileChanged, "", `{"session_id": "s-1", "file_path": `+strconv.Quote(path)+`}`); code != 2 || !strings.Contains(x.err.String(), "asked by hub at 2026-11-29 17:52Z (request "+r.Nonce+")") {
		t.Fatalf("the wake named no asker: %d %q", code, x.err.String())
	}
	if d := told(); len(d) != 1 || d[0]["via"] != "wake" || d[0]["by"] != "hub" || d[0]["nonce"] != r.Nonce || !strings.Contains(d[0][keyReason].(string), "asked by hub") {
		t.Fatalf("the wake's telling recorded as %v", d)
	}
	if err := marks.Refused(t.Context(), x.d.Dirs, "acme", "builder-2", r); err != nil {
		t.Fatal(err)
	}
	turns("a stop refused")
	if n := len(told()); n != 1 {
		t.Fatalf("a refused stop told again: %v", told())
	}
	again, err := marks.Ask(t.Context(), x.d.Dirs, "acme", "builder-2", marks.Request{Session: "s-1", By: "operator", Asked: asked.Add(time.Hour)})
	if err != nil || again.Nonce == r.Nonce {
		t.Fatalf("a new ask after the refusal: %v %v", again, err)
	}
	if x.run(EvStop, "", `{"session_id": "s-1"}`); !strings.Contains(x.out.String(), `"decision":"block"`) || !strings.Contains(x.out.String(), "asked by operator at 2026-11-29 18:52Z") {
		t.Fatalf("the new ask's block: %s", x.out.String())
	}
	if d := told(); len(d) != 2 || d[1]["via"] != "stop" || d[1]["by"] != "operator" {
		t.Fatalf("the stop's telling recorded as %v", d)
	}
}

// A Stop reads the stand-down request under the folders its run read at its
// start, never under the environment's: one asked there blocks the
// Stop, and one asked only under the environment's is not this run's.
//
// What it costs when this fails: a stop asks under one state folder and the
// session's hook reads another, so the session is never told, and the stop
// waits out its whole wait for nothing.
func TestTheStopReadsTheStandDownUnderTheRunsFolders(t *testing.T) { //nolint:paralleltest // serial: its fixture sets XDG_STATE_HOME and XDG_DATA_HOME
	x := newFixture(t, "builder-2", "building")
	env := x.d.Dirs
	x.d.Dirs.State = t.TempDir()
	if _, err := marks.Ask(t.Context(), env, "acme", "builder-2", marks.Request{Session: "s-1", By: "operator", Asked: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if x.run(EvStop, "", `{"session_id": "s-1"}`); x.out.Len() != 0 {
		t.Errorf("a request under the environment's folders blocked the run's Stop: %s", x.out.String())
	}
	if _, err := marks.Ask(t.Context(), x.d.Dirs, "acme", "builder-2", marks.Request{Session: "s-1", By: "operator", Asked: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if x.run(EvStop, "", `{"session_id": "s-1"}`); !strings.Contains(x.out.String(), `"decision":"block"`) {
		t.Errorf("a request under the run's folders %s did not block its Stop: %s", x.d.Dirs.State, x.out.String())
	}
}
