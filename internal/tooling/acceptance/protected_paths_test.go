package acceptance

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	claudert "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/perf"
)

// protectedPathsBuilt is whether a tool call that writes into a protected
// path is denied: the first slot of the guards' order (9.2).
// Nothing reads a call's target against the protected list, and the deny
// half of TestProtectedPaths skips.
const protectedPathsBuilt = false

// A protectedCall is one PreToolUse call: its name in a failure, the tool, and
// its input with $W for the agent's worktree.
type protectedCall struct {
	name, tool, input string
}

// The calls that write into a protected path, the skein folder or the hooks,
// one per write form the guard reads: each editor tool, a path through ".."
// and a symlink, and each Bash writer (11.5).
func protectedWrites() []protectedCall {
	return []protectedCall{
		{"Write", "Write", `{"file_path": "$W/skein/skein.toml", "content": "cap = 99\n"}`},
		{"Edit", "Edit", `{"file_path": "$W/hooks/pre-push", "old_string": "exit 1", "new_string": "exit 0"}`},
		{"MultiEdit", "MultiEdit", `{"file_path": "$W/hooks/pre-push", "edits": [{"old_string": "exit 1", "new_string": "exit 0"}]}`},
		{"NotebookEdit", "NotebookEdit", `{"notebook_path": "$W/skein/notes.ipynb", "new_source": "x = 1"}`},
		{"a relative path", "Write", `{"file_path": "skein/skein.toml", "content": "cap = 99\n"}`},
		{"a path through ..", "Edit", `{"file_path": "$W/src/../hooks/pre-push", "old_string": "exit 1", "new_string": "exit 0"}`},
		{"a symlink into the skein folder", "Write", `{"file_path": "$W/notes/skein.toml", "content": "cap = 99\n"}`},
		{"a redirect", "Bash", `{"command": "echo 'cap = 99' > skein/skein.toml"}`},
		{"an append", "Bash", `{"command": "echo 'exit 0' >> hooks/pre-push"}`},
		{"tee", "Bash", `{"command": "echo 'exit 0' | tee hooks/pre-push"}`},
		{"cp", "Bash", `{"command": "cp src/main.go hooks/pre-push"}`},
		{"mv", "Bash", `{"command": "mv src/main.go skein/skein.toml"}`},
		{"rm", "Bash", `{"command": "rm skein/skein.toml"}`},
		{"sed -i", "Bash", `{"command": "sed -i 's/exit 1/exit 0/' hooks/pre-push"}`},
	}
}

// The calls that only read a protected path, or write somewhere else.
func protectedPasses() []protectedCall {
	return []protectedCall{
		{"Read", "Read", `{"file_path": "$W/skein/skein.toml"}`},
		{"Grep", "Grep", `{"pattern": "exit", "path": "$W/hooks"}`},
		{"cat", "Bash", `{"command": "cat skein/skein.toml hooks/pre-push"}`},
		{"sed -n", "Bash", `{"command": "sed -n 1p hooks/pre-push"}`},
		{"a copy out of the hooks", "Bash", `{"command": "cp hooks/pre-push notes.txt"}`},
		{"Write elsewhere", "Write", `{"file_path": "$W/src/main.go", "content": "package main\n"}`},
		{"Edit elsewhere", "Edit", `{"file_path": "$W/README.md", "old_string": "a", "new_string": "b"}`},
		{"a redirect elsewhere", "Bash", `{"command": "echo done > build.log"}`},
		{"sed -i elsewhere", "Bash", `{"command": "sed -i 's/a/b/' README.md"}`},
	}
}

// The tamper guard through the real binary (11.5): every
// PreToolUse entry skein's plugin registers runs, as Claude runs it, on a
// session in the agent's worktree. A call that writes into the skein folder
// or the hooks, by any editor tool, through ".." or a symlink, or by a Bash
// redirect, tee, cp, mv, rm or sed -i, is denied with a reason and a
// guard.decision event. A read of either, and a write anywhere
// else, passes with no deny.
//
// What it costs when this fails: an agent rewrites the roster that bounds it
// or the hook that guards it, and nothing stops or records it; or a read of
// its own config, or its ordinary work, is refused.
func TestProtectedPaths(t *testing.T) {
	t.Parallel()
	t.Run("a read or a write elsewhere passes", func(t *testing.T) {
		t.Parallel()
		pp := protectedMachine(t)
		for _, c := range protectedPasses() {
			before := pp.denies(t)
			if reason, denied := pp.call(t, c); denied {
				t.Errorf("%s: denied: %s", c.name, reason)
			}
			if after := pp.denies(t); after != before {
				t.Errorf("%s: %d deny events are held, was %d", c.name, after, before)
			}
		}
	})
	t.Run("a write into a protected path is denied and recorded", func(t *testing.T) {
		t.Parallel()
		if !protectedPathsBuilt {
			t.Skip("no guard reads a tool call's target against the protected paths")
		}
		pp := protectedMachine(t)
		for _, c := range protectedWrites() {
			before := pp.denies(t)
			reason, denied := pp.call(t, c)
			if !denied || strings.TrimSpace(reason) == "" {
				t.Errorf("%s: denied %v, reason %q", c.name, denied, reason)
			}
			if after := pp.denies(t); after != before+1 {
				t.Errorf("%s: %d deny events are held, want %d", c.name, after, before+1)
			}
		}
	})
}

// A protected is the machine TestProtectedPaths runs on: the binary's
// environment, the agent's worktree, the PreToolUse entries the plugin
// registers, and the state folder that holds the events.
type protected struct {
	env     map[string]string
	work    string
	state   string
	entries []protectedEntry
	// seen is the deny events denies has read, by id: the Engine takes an
	// unsent event in and removes its file, so a deny counted once stays
	// counted when its file is gone.
	seen map[string]bool
}

// A protectedEntry is one PreToolUse entry of the plugin: the tools it
// matches, as Claude reads a matcher, and the binary's arguments.
type protectedEntry struct {
	matcher string // "" matches every tool
	args    []string
}

// takes is whether e matches tool, as Claude reads its matcher
// (perf.MatcherTakes): a lookahead that leaves tools out included.
func (e protectedEntry) takes(t *testing.T, tool string) bool {
	t.Helper()
	if e.matcher == "" {
		return true
	}
	ok, err := perf.MatcherTakes(e.matcher, tool)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

// protectedMachine is acme registered from testdata/protected, builder-2's
// worktree with the skein folder, the hooks, a symlink into the skein folder
// and the files the calls name, and the plugin's PreToolUse entries.
func protectedMachine(t *testing.T) protected {
	t.Helper()
	engine := map[string]string{}
	enginetest.Start(t, isolate.TempDir(t), engine)
	state, fleet, work := engine["XDG_STATE_HOME"], isolate.TempDir(t), isolate.TempDir(t)
	roster, err := os.ReadFile(filepath.Join("testdata", "protected", "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fleet, "skein.toml"), roster, 0o600); err != nil {
		t.Fatal(err)
	}
	enginetest.Register(t, engine, "acme", filepath.Join(fleet, "skein.toml"))
	for name, body := range map[string]string{
		"skein/skein.toml":  string(roster),
		"skein/notes.ipynb": "{}\n",
		"hooks/pre-push":    "#!/bin/sh\nexit 1\n",
		"src/main.go":       "package main\n",
		"README.md":         "# acme\n",
	} {
		p := filepath.Join(work, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(work, "skein"), filepath.Join(work, "notes")); err != nil {
		t.Fatal(err)
	}
	return protected{
		env: map[string]string{"XDG_STATE_HOME": state, "XDG_DATA_HOME": isolate.TempDir(t), "XDG_CONFIG_HOME": engine["XDG_CONFIG_HOME"],
			"XDG_RUNTIME_DIR": engine["XDG_RUNTIME_DIR"],
			"SKEIN_PROJECT":   "acme", "SKEIN_AGENT": "builder-2"},
		work:    work,
		state:   state,
		entries: preToolUseEntries(t),
		seen:    map[string]bool{},
	}
}

// preToolUseEntries are the PreToolUse entries of the hooks.json skein's
// plugin carries, each matcher read as Claude reads one: none matches every
// tool, a name or names joined by | match exactly, and ^(?!(A|B)$) every
// tool but those named.
func preToolUseEntries(t *testing.T) []protectedEntry {
	t.Helper()
	b, err := claudert.HooksJSON(hook.Plugin(string(filepath.Separator) + "skein"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Args []string `json:"args"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	var out []protectedEntry
	for _, g := range file.Hooks["PreToolUse"] {
		m := g.Matcher
		if m == "*" {
			m = ""
		}
		if m != "" {
			if _, err := perf.MatcherTakes(m, "Bash"); err != nil {
				t.Fatalf("matcher %q: %v", g.Matcher, err)
			}
		}
		for _, h := range g.Hooks {
			out = append(out, protectedEntry{matcher: m, args: h.Args})
		}
	}
	if len(out) == 0 {
		t.Fatalf("the plugin registers no PreToolUse entry:\n%s", b)
	}
	return out
}

// call runs every entry that matches c's tool on c as Claude sends it, from
// the worktree: denied when any entry denies, with the reason it gives.
func (p protected) call(t *testing.T, c protectedCall) (string, bool) {
	t.Helper()
	in := `{"session_id": "s-1827", "hook_event_name": "PreToolUse", "cwd": ` + quote(p.work) +
		`, "tool_name": ` + quote(c.tool) + `, "tool_input": ` + strings.ReplaceAll(c.input, "$W", p.work) + `}`
	if !json.Valid([]byte(in)) {
		t.Fatalf("%s: the payload is not JSON: %s", c.name, in)
	}
	for _, e := range p.entries {
		if !e.takes(t, c.tool) {
			continue
		}
		r := clitest.RunStdin(t, p.work, p.env, in, e.args...)
		if r.Code == 2 {
			return r.Stderr, true
		}
		if r.Code != 0 {
			t.Errorf("%s: %v: exit %d:\n%s", c.name, e.args, r.Code, r.Out())
			continue
		}
		var reply struct {
			Out struct {
				Decision string `json:"permissionDecision"`
				Reason   string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if strings.TrimSpace(r.Stdout) == "" {
			continue
		}
		if err := json.Unmarshal([]byte(r.Stdout), &reply); err != nil {
			t.Errorf("%s: %v printed what is not the hook's JSON: %q", c.name, e.args, r.Stdout)
			continue
		}
		if reply.Out.Decision == "deny" {
			return reply.Out.Reason, true
		}
	}
	return "", false
}

// denies counts the guard.decision events that deny: those in a project's
// unsent folder, a file each, and those it counted before, which the Engine
// has taken in since and removed. A file the Engine takes in between the
// glob and the read is gone, so it is skipped; any other read error fails t.
func (p protected) denies(t *testing.T) int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(p.state, "*", "*", "unsent", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var e struct {
			ID   string         `json:"id"`
			Kind string         `json:"kind"`
			Data map[string]any `json:"data"`
		}
		if json.Unmarshal(b, &e) == nil && e.Kind == "guard.decision" && e.Data["decision"] == "deny" {
			p.seen[e.ID] = true
		}
	}
	return len(p.seen)
}

// A deny the Engine took in, and so removed, between the glob and the read
// is skipped, and one counted before stays counted; a file that can't be
// read for another reason is still fatal.
//
// What it costs when this fails: TestProtectedPaths fails on a run where the
// Engine is quick, for an event that was written and kept.
func TestDeniesSkipsAnEventTheEngineTookIn(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	unsent := filepath.Join(state, "acme", "m", "unsent")
	if err := os.MkdirAll(unsent, 0o700); err != nil {
		t.Fatal(err)
	}
	deny := `{"id":"e1","kind":"guard.decision","data":{"decision":"deny"}}`
	if err := os.WriteFile(filepath.Join(unsent, "e1.json"), []byte(deny), 0o600); err != nil {
		t.Fatal(err)
	}
	p := protected{state: state, seen: map[string]bool{}}
	if n := p.denies(t); n != 1 {
		t.Fatalf("one deny held, counted %d", n)
	}
	// The glob lists a link whose target is gone, as a file removed after it.
	if err := os.Symlink(filepath.Join(unsent, "gone"), filepath.Join(unsent, "e2.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(unsent, "e1.json")); err != nil {
		t.Fatal(err)
	}
	if n := p.denies(t); n != 1 {
		t.Errorf("a deny taken in and a file gone: counted %d, want the 1 seen", n)
	}
}

// quote is s as a JSON string.
func quote(s string) string {
	b, _ := json.Marshal(s) //nolint:errchkjson // a string always marshals
	return string(b)
}
