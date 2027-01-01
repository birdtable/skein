package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-files/trust/trusttest"

	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// pluginGolden is the hooks.json the plugin writes for the hook's own spec.
const pluginGolden = "testdata/golden/plugin-hooks.json"

// installed is where the golden file says skein is.
const installed = "/box/skein"

// The plugin's hooks.json, for the hook's spec, is a golden file, byte for
// byte the one internal/hook wrote before the writer moved here (#947):
// every hook event skein registers, in exec form, the same for every agent
// of every project, and onFailure "block" on the gate and the ask guard and
// on nothing else. Two writes are the same bytes. SKEIN_GOLDEN=write
// rewrites it.
//
// What it costs when this fails: every session skein starts loads hooks
// that differ from the ones reviewed, and a guard that can't run lets every
// push or question through.
func TestHooksJSON(t *testing.T) {
	t.Parallel()
	program := filepath.ToSlash(abs(installed))
	b, err := HooksJSON(hook.Plugin(program))
	if err != nil {
		t.Fatal(err)
	}
	// The golden file names the program without the drive a system may give it.
	b = bytes.ReplaceAll(b, []byte(program), []byte(installed))
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(pluginGolden, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(pluginGolden)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(want) {
		t.Errorf("hooks.json is not %s (SKEIN_GOLDEN=write writes it again):\n--- got\n%s\n--- want\n%s", pluginGolden, b, want)
	}
	if again, _ := HooksJSON(hook.Plugin(program)); strings.ReplaceAll(string(again), program, installed) != string(b) {
		t.Error("two writes differ")
	}
}

// madeUp is a made-up plugin spec, for the writer's own tests.
func madeUp() spec.PluginSpec {
	return spec.PluginSpec{Program: abs("/box/acme/skein"), Events: []string{"SessionStart", "PreToolUse", "Stop", "FileChanged"},
		Budget:   func(ev, word string) int { return len(ev) + len(word) },
		Rewake:   map[string]string{"SessionStart": "wake", "FileChanged": ""},
		Closed:   map[string]string{"gate": "Bash", "ask": "AskUserQuestion"},
		Skills:   map[string]string{"standdown": "---\nname: standdown\n---\n"},
		Contract: 7}
}

// The writer, over a made-up spec: every event the spec names is
// registered, each entry runs `<program> hook claude <event> [word]` within
// the spec's budget for it, the rewake entries carry asyncRewake, and only
// a closed guard's entry carries onFailure, on PreToolUse, matching the
// guard's tools. BinaryIn reads the program back.
//
// What it costs when this fails: a closed guard that fails open, a wake
// that never comes, or a stale plugin that setup cannot tell from the
// installed one.
func TestThePluginsHooksFile(t *testing.T) {
	t.Parallel()
	s := madeUp()
	b, err := HooksJSON(s)
	if err != nil {
		t.Fatal(err)
	}
	var h hooksFile
	if err := json.Unmarshal(b, &h); err != nil {
		t.Fatal(err)
	}
	closed, rewake := 0, []string{}
	for _, ev := range s.Events {
		if len(h.Hooks[ev]) == 0 {
			t.Errorf("%s is not registered", ev)
		}
	}
	for ev, groups := range h.Hooks {
		for _, g := range groups {
			for _, c := range g.Hooks {
				word := ""
				if len(c.Args) == 4 {
					word = c.Args[3]
				}
				if c.Command != s.Program || c.Args[0] != "hook" || c.Args[1] != binary || c.Args[2] != ev || c.Timeout != s.Budget(ev, word) {
					t.Errorf("%s: %+v", ev, c)
				}
				if c.AsyncRewake {
					rewake = append(rewake, ev+" "+word)
				}
				if c.OnFailure != "" {
					closed++
					if ev != eventPreToolUse || c.OnFailure != "block" || s.Closed[word] != g.Matcher {
						t.Errorf("onFailure on %s %v", ev, c.Args)
					}
				}
			}
		}
	}
	slices.Sort(rewake)
	if closed != len(s.Closed) || strings.Join(rewake, ",") != "FileChanged ,SessionStart wake" {
		t.Errorf("%d closed entries, rewake %v", closed, rewake)
	}
	if got, err := (Plugin{}).BinaryIn(b); got != s.Program || err != nil {
		t.Errorf("BinaryIn: %q, %v", got, err)
	}
	if _, err := (Plugin{}).BinaryIn([]byte(`{"hooks": {}}`)); err == nil {
		t.Error("BinaryIn of hooks with no command")
	}
}

// Where a release has the small hook program, every entry the Engine is asked
// for runs it, and so does the wait at a stop, and the entries only skein
// answers (a session's start, a watched file) run skein, which is the program
// BinaryIn reads back.
//
// What it costs when this fails: each tool call starts the whole of skein, an
// idle agent waits in the whole of skein, or skein takes the small program for the
// installed skein and writes the machine's plugin again at every start.
func TestTheSmallProgramRunsWhatTheEngineIsAskedFor(t *testing.T) {
	t.Parallel()
	s := hook.Plugin(abs("/box/skein"))
	s.Small = abs("/box/skein-hook")
	b, err := HooksJSON(s)
	if err != nil {
		t.Fatal(err)
	}
	var h hooksFile
	if err := json.Unmarshal(b, &h); err != nil {
		t.Fatal(err)
	}
	ran := map[string]int{}
	for ev, groups := range h.Hooks {
		for _, g := range groups {
			for _, c := range g.Hooks {
				word := strings.Join(c.Args[3:], " ")
				want := s.Small
				if s.Own(ev, word) {
					want = s.Program
				}
				if c.Command != want {
					t.Errorf("%s %s runs %s, want %s", ev, word, c.Command, want)
				}
				ran[c.Command]++
			}
		}
	}
	if w := h.Hooks[hook.EvStop][0].Hooks; len(w) != 2 || w[1].Command != s.Small || !w[1].AsyncRewake {
		t.Errorf("the wait at a stop is %+v, want the small program's, run in the background", w)
	}
	if ran[s.Small] == 0 || ran[s.Program] == 0 {
		t.Errorf("entries by program: %v", ran)
	}
	if got, err := (Plugin{}).BinaryIn(b); got != s.Program || err != nil {
		t.Errorf("BinaryIn: %q, %v, want skein", got, err)
	}
	s.Small = "skein-hook"
	if _, err := HooksJSON(s); err == nil {
		t.Error("a relative hook program was written into the plugin")
	}
}

// A relative program is refused, by the hooks and the write alike; the
// files are written 0600, with each skill as its SKILL.md and the manifest
// naming the contract.
//
// What it costs when this fails: a hook that cannot start because its
// path is relative, or a plugin another account on the machine can rewrite.
func TestWritePlugin(t *testing.T) {
	t.Parallel()
	s := madeUp()
	rel := s
	rel.Program = "skein"
	if _, err := HooksJSON(rel); err == nil {
		t.Error("a relative program was written into the plugin")
	}
	dir := isolate.TempDir(t)
	if err := (Plugin{}).WritePlugin(dir, rel); err == nil {
		t.Error("WritePlugin with a relative program")
	}
	if err := (Plugin{}).WritePlugin(dir, s); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"hooks/hooks.json", ".claude-plugin/plugin.json", "skills/standdown/SKILL.md"} {
		trusttest.Perm(t, filepath.Join(dir, p), 0o600)
	}
	if got := (Plugin{}).HooksFile(dir); got != filepath.Join(dir, "hooks", "hooks.json") {
		t.Errorf("HooksFile: %s", got)
	}
	m, _ := os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json"))
	if !strings.Contains(string(m), `"hookContract": 7`) || !strings.Contains(string(m), `"name": "skein"`) {
		t.Errorf("the manifest:\n%s", m)
	}
}

// The small hook program tells a session that answers one prompt and ends
// as the event's reader does.
//
// What it costs when this fails: a claude -p run never ends while the small
// program waits at its stop, or an agent's session has no wait at all.
func TestTheSmallProgramKnowsAPrintSessionAsTheReaderDoes(t *testing.T) {
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "")
	for _, entry := range []string{"", "cli", "sdk-cli", "sdk-ts"} {
		t.Setenv("CLAUDE_CODE_ENTRYPOINT", entry)
		e, err := ReadEvent(strings.NewReader(`{"hook_event_name":"Stop"}`))
		if err != nil {
			t.Fatal(err)
		}
		if got := hookask.PrintSession(os.Getenv); got != e.PrintMode {
			t.Errorf("CLAUDE_CODE_ENTRYPOINT=%q: the small program says %v, the reader %v", entry, got, e.PrintMode)
		}
	}
}
