package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// status reads a wait from Claude's list as the list holds it while a
// subagent sat at a prompt: hub's interactive session "waiting" on a
// permission prompt, and builder's background session blocked on one.
// The Engine's rows hold no hook event a state is read from (only tool
// events). Until a tool event of the session comes after the wait was set,
// both read waiting on you; once one does, each reads working, from the hook.
//
// What it costs when this fails: status says a person is needed for as long
// as the list keeps a wait nobody answers (4 Nov: 48 minutes), while the
// agent works.
func TestStatusReadsAListsWaitOlderThanTheLastToolEventAsWorking(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	agents := filepath.Join(p.home, "agents")
	write := func(path, body string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []string{"hub", "builder"} {
		if err := os.MkdirAll(filepath.Join(agents, a), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	set := time.Now().Add(-40 * time.Minute).Truncate(time.Millisecond)
	ms := strconv.FormatInt(set.UnixMilli(), 10)
	write(filepath.Join(p.claude, "fake-agents.json"), `[`+
		`{"sessionId":"s-hub","pid":101,"cwd":`+js(filepath.Join(agents, "hub"))+`,"kind":"interactive","status":"waiting","waitingFor":"permission prompt","startedAt":1},`+
		`{"sessionId":"s-b2","pid":102,"cwd":`+js(filepath.Join(agents, "builder"))+`,"kind":"background","status":"waiting","waitingFor":"permission prompt","id":"a1b2","state":"blocked","startedAt":2}]`)
	// the records fill the time each wait was set, which the list lacks
	write(filepath.Join(p.claude, "sessions", "101.json"), `{"pid":101,"cwd":`+js(filepath.Join(agents, "hub"))+`,"sessionId":"s-hub","status":"waiting","procStart":"x","statusUpdatedAt":`+ms+`}`)
	write(filepath.Join(p.claude, "sessions", "102.json"), `{"pid":102,"cwd":`+js(filepath.Join(agents, "builder"))+`,"sessionId":"s-b2","status":"waiting","procStart":"x","statusUpdatedAt":`+ms+`}`)
	swap(t, &proc.StartOf, func(int) (string, error) { return "x", nil })

	read := func(name string, hooks []spec.LastHook) map[string]AgentStatus {
		t.Helper()
		swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{hooks: hooks} })
		r, code := ReadStatus(t.Context(), envDirs(t), p.file)
		if code != 0 {
			t.Fatalf("%s: status ended %d", name, code)
		}
		got := map[string]AgentStatus{}
		for _, a := range r.Agents {
			got[a.Name] = a
		}
		return got
	}
	tools := func(at time.Time) []spec.LastHook {
		return []spec.LastHook{{Session: "s-hub", Agent: "hub", Tool: at}, {Session: "s-b2", Agent: "builder", Tool: at}}
	}
	for _, c := range []struct {
		name   string
		hooks  []spec.LastHook
		state  string
		source string
	}{
		{"no tool event", nil, "waiting on you", spec.SourceList},
		{"a tool event before the wait", tools(set.Add(-time.Minute)), "waiting on you", spec.SourceList},
		{"a tool event since", tools(set.Add(time.Minute)), "working", "hook"},
	} {
		got := read(c.name, c.hooks)
		for _, name := range []string{"hub", "builder"} {
			if a := got[name]; a.State != c.state || a.Source != c.source {
				t.Errorf("%s: %s %+v, want %s from %s", c.name, name, a, c.state, c.source)
			}
		}
	}
}

// status reads an agent whose turn ended, and which sits in Claude's async
// Stop wait, as idle from its hook events, though the list counts the session
// as busy while that wait runs: the hook events are R5's first word, the list
// the next. With no row of the session in the Engine, the list says. A stop
// settles on the same reading (Crew.StoodDown: idle, the request delivered).
//
// What it costs when this fails: a clean, pushed agent idle at its prompt
// reads working, so its stop never settles and park refuses it (seen: three
// stops of 10 minutes each).
func TestStatusReadsAnAgentInItsStopWaitAsIdleFromItsHookEvents(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	hub := filepath.Join(p.home, "agents", "hub")
	for _, d := range []string{filepath.Join(p.claude, "sessions"), hub} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for path, body := range map[string]string{
		filepath.Join(p.claude, "fake-agents.json"):     `[{"sessionId":"s-hub","pid":101,"cwd":` + js(hub) + `,"kind":"interactive","status":"busy","startedAt":1}]`,
		filepath.Join(p.claude, "sessions", "101.json"): `{"pid":101,"cwd":` + js(hub) + `,"sessionId":"s-hub","status":"busy","procStart":"x"}`,
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	swap(t, &proc.StartOf, func(int) (string, error) { return "x", nil })
	ended := time.Now().Add(-40 * time.Minute)
	for _, c := range []struct {
		name   string
		hooks  []spec.LastHook
		state  string
		source string
	}{
		{"its turn ended, the Stop wait running", []spec.LastHook{{Session: "s-hub", Agent: "hub", Kind: "turn.end", At: ended, Tool: ended.Add(-time.Second)}}, "idle", "hook"},
		{"no row of the session", nil, "working", spec.SourceList},
	} {
		swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{hooks: c.hooks} })
		r, code := ReadStatus(t.Context(), envDirs(t), p.file)
		if code != 0 {
			t.Fatalf("%s: status ended %d", c.name, code)
		}
		i := slices.IndexFunc(r.Agents, func(a AgentStatus) bool { return a.Name == "hub" })
		if i < 0 {
			t.Fatalf("%s: no hub in %+v", c.name, r.Agents)
		}
		if a := r.Agents[i]; a.State != c.state || a.Source != c.source {
			t.Errorf("%s: hub %+v, want %s from %s", c.name, a, c.state, c.source)
		}
	}
}

// status names what a permission prompt asks for, from the hook's attention
// line, in the note of the agent waiting at it, the text's and --json's; a
// wait with no call recorded says the prompt alone, as before.
//
// What it costs when this fails: a lead reads "waiting on you, permission
// prompt" and can't tell the agent which route to take instead, and the
// agent sits until a person opens its session.
func TestStatusNamesTheCallAPermissionPromptAsksFor(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	agents := filepath.Join(p.home, "agents")
	if err := os.MkdirAll(filepath.Join(agents, "hub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(p.claude, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte(`[{"sessionId":"s-hub","pid":101,"cwd":`+js(filepath.Join(agents, "hub"))+`,"kind":"interactive","status":"busy","startedAt":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.claude, "sessions", "101.json"), []byte(`{"pid":101,"cwd":`+js(filepath.Join(agents, "hub"))+`,"sessionId":"s-hub","status":"busy","procStart":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	swap(t, &proc.StartOf, func(int) (string, error) { return "x", nil })
	at := time.Now().Add(-time.Minute)
	for _, c := range []struct{ name, call, want string }{
		{"a call recorded", "Bash: git add -A", "permission prompt; it asks for Bash: git add -A"},
		{"none recorded", "", "permission prompt"},
	} {
		swap(t, &EngineReads, func(string) spec.EngineReads {
			return engineReads{hooks: []spec.LastHook{{Session: "s-hub", Agent: "hub", Kind: "attention", Why: "permission", Call: c.call, At: at}}}
		})
		r, code := ReadStatus(t.Context(), envDirs(t), p.file)
		if code != 0 {
			t.Fatalf("%s: status ended %d", c.name, code)
		}
		var hub AgentStatus
		for _, a := range r.Agents {
			if a.Name == "hub" {
				hub = a
			}
		}
		if hub.State != "waiting on you" || hub.Note != c.want {
			t.Errorf("%s: %+v", c.name, hub)
		}
	}
}
