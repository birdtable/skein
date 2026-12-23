package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// status reads Claude's own list in every config home: the default and a
// second account's home machine.toml names. Each agent says which home it
// runs in, and a waiting one why; a home machine.toml names that is not
// there is in unread, never skipped.
//
// What it costs when this fails: an agent on a second account reads as
// unknown, or a missing home goes unsaid.
func TestStatusReadsEveryHomesList(t *testing.T) {
	def, work, data, cfg := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", def)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	agents := filepath.Join(envDirs(t).Data, "acme", "agents")
	write := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []string{"hub", "builder-2"} {
		if err := os.MkdirAll(filepath.Join(agents, a), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(def, "fake-agents.json"), `[{"sessionId":"s-hub","pid":101,"cwd":`+js(filepath.Join(agents, "hub"))+`,"kind":"interactive","status":"waiting","waitingFor":"permission prompt","startedAt":1}]`)
	write(filepath.Join(work, "fake-agents.json"), `[{"sessionId":"s-b2","pid":102,"cwd":`+js(filepath.Join(agents, "builder-2"))+`,"kind":"interactive","status":"busy","startedAt":2}]`)
	write(filepath.Join(envDirs(t).Config, "machine.toml"), "[accounts]\nhomes = [{ label = \"work\", dir = '"+work+"' }, { label = \"spare\", dir = '"+filepath.Join(work, "gone")+"' }]\n")
	swap(t, &proc.StartOf, func(int) (string, error) { return "x", nil })

	out, code := capture(t, func() int {
		return Status(envDirs(t), StatusOptions{File: "../../app/rostertree/testdata/acme.toml", JSON: true})
	})
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var r StatusReport
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	got := map[string]AgentStatus{}
	for _, a := range r.Agents {
		got[a.Name] = a
	}
	if h := got["hub"]; h.State != "waiting on you" || h.Note != "permission prompt" || h.Home != "default" {
		t.Errorf("hub: %+v", h)
	}
	if b := got["builder-2"]; b.State != "working" || b.Home != "work" {
		t.Errorf("builder-2: %+v", b)
	}
	if u := strings.Join(r.Unread, "\n"); !strings.Contains(u, "spare: the config home could not be read") || strings.Contains(u, work) {
		t.Errorf("unread: %v", r.Unread)
	}

	// Every home lost: the default's list and records both fail, and
	// machine.toml names none. status cannot say anything, and ends failed.
	write(filepath.Join(envDirs(t).Config, "machine.toml"), "")
	t.Setenv("FAKE_CLAUDE_MODE", "fail")
	if err := os.RemoveAll(filepath.Join(def, "sessions")); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(def, "sessions"), "a file")
	if _, code := capture(t, func() int {
		return Status(envDirs(t), StatusOptions{File: "../../app/rostertree/testdata/acme.toml", JSON: true})
	}); code != ending.Code(ending.Failed) {
		t.Errorf("no home read: exit %d", code)
	}
}

// open prints the line of the first opener that holds the session, and runs
// nothing: claude attach in the work home for a background builder-2. The
// hub runs under acme's launcher, Superset, so it is 69 with why, as is an agent with no live session; an agent the
// roster does not declare is 64. The tmux line is held by the openers' own
// test (internal/adapters/runtime/claude).
//
// What it costs when this fails: open runs a launcher, or prints the wrong opener's line for a session.
func TestOpenPrintsTheLineAndRunsNothing(t *testing.T) {
	def, work, data, cfg := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", def)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	agents := filepath.Join(envDirs(t).Data, "acme", "agents")
	write := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []string{"hub", "builder-2"} {
		if err := os.MkdirAll(filepath.Join(agents, a), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(def, "fake-agents.json"), `[{"sessionId":"s-hub","pid":101,"cwd":`+js(filepath.Join(agents, "hub"))+`,"kind":"interactive","status":"idle","startedAt":1}]`)
	write(filepath.Join(work, "fake-agents.json"), `[{"sessionId":"s-b2","pid":102,"cwd":`+js(filepath.Join(agents, "builder-2"))+`,"kind":"background","status":"busy","id":"a1b2","state":"working","startedAt":2}]`)
	write(filepath.Join(envDirs(t).Config, "machine.toml"), "[accounts]\nhomes = [{ label = \"work\", dir = '"+work+"' }]\n")
	swap(t, &proc.StartOf, func(int) (string, error) { return "x", nil })
	posixShell(t)
	file := "../../app/rostertree/testdata/acme.toml"
	for agent, want := range map[string]string{"builder-2": "env CLAUDE_CONFIG_DIR=" + work + " claude attach a1b2"} {
		out, code := capture(t, func() int { return Open(t.Context(), OpenOptions{File: file, Agent: agent}) })
		// read without its quotes: the shell's quoting of a folder has its own test
		if code != 0 || !strings.Contains(strings.ReplaceAll(out, "'", ""), want) {
			t.Errorf("%s: exit %d\n%s", agent, code, out)
		}
	}
	if out, code := capture(t, func() int { return Open(t.Context(), OpenOptions{File: file, Agent: "hub"}) }); code != ending.Code(ending.Failed) || !strings.Contains(out, "superset") {
		t.Errorf("hub under Superset: exit %d\n%s", code, out)
	}
	if _, code := capture(t, func() int { return Open(t.Context(), OpenOptions{File: file, Agent: "shop-lead"}) }); code != ending.Code(ending.Failed) {
		t.Errorf("no live session: exit %d", code)
	}
	if _, code := capture(t, func() int { return Open(t.Context(), OpenOptions{File: file, Agent: "nobody"}) }); code != ending.Code(ending.Usage) {
		t.Errorf("no such agent: exit %d", code)
	}
}

// status has skein-engine read an agent's context from its session's
// transcript, and names it with the limit its kind sets: hub's session's
// last reply used 1,210 tokens of its kind's 100,000. With the Engine down
// it says so, and the context is unread: nil, never 0, in --json too.
//
// What it costs when this fails: status said "context unread of 100,000"
// beside a view that drew the figure from the same transcript, or 0 of
// 100,000 when nothing read it, and a lead parks or wakes on that.
func TestStatusReadsTheContextAsTheViewDoes(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
hub = { kind = "lead", repo = "me/acme" }
`)
	kinds := filepath.Join(filepath.Dir(p.file), "kinds")
	if err := os.MkdirAll(kinds, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kinds, "lead.toml"), []byte("context = 100_000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.session(t, map[string]string{"hub": "idle"})
	wt := filepath.Join(p.home, "agents", "hub")
	if err := os.MkdirAll(wt, 0o700); err != nil {
		t.Fatal(err)
	}
	reply := `{"sessionId":"11111111-1111-4111-8111-111111111110","type":"assistant","timestamp":"2026-10-21T08:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200}}}` + "\n"
	tx := transcript.Path(p.claude, wt, "11111111-1111-4111-8111-111111111110")
	if err := os.MkdirAll(filepath.Dir(tx), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tx, []byte(reply), 0o600); err != nil {
		t.Fatal(err)
	}
	swap(t, &proc.StartOf, func(int) (string, error) { return "x", nil })
	out, code := capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file}) })
	if code != 0 || !strings.Contains(out, "context 1,210 of 100,000") || strings.Contains(out, "context unread") {
		t.Errorf("status: exit %d\n%s", code, out)
	}
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{err: spec.ErrEngineDown} })
	r, _ := ReadStatus(t.Context(), envDirs(t), p.file)
	if len(r.Agents) != 1 || r.Agents[0].Context != nil || !strings.Contains(strings.Join(r.Unread, "\n"), "the agents' contexts: skein-engine's read of their transcripts: "+spec.ErrEngineDown.Error()) {
		t.Errorf("with the Engine down: %+v, unread %q", r.Agents, r.Unread)
	}
	if js, _ := capture(t, func() int { return Status(envDirs(t), StatusOptions{File: p.file, JSON: true}) }); !strings.Contains(js, `"context": null`) {
		t.Errorf("--json with the Engine down holds no null context:\n%s", js)
	}
	if got := transcript.ContextOf([]string{p.claude}, spec.ContextAsk{Agent: "hub", Dir: wt, Session: "11111111-1111-4111-8111-111111111110"}, time.Now()); got.Context == nil || *got.Context != 1210 {
		t.Errorf("the Engine's reader: %+v", got)
	}
}
