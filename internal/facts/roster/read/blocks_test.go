package read

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func runtimeOf(t *testing.T, level, show string, src []byte) Runtime {
	t.Helper()
	r, finds, err := RuntimeBlocks(level, show, src)
	if err != nil || len(finds) != 0 {
		t.Fatalf("%s: %v %v", show, err, finds)
	}
	return r
}

// [runtime.claude] in a kind's file and in an agent's is read at each
// level, every key kept as TOML read it with its line, a list over several
// lines at its key's line and a table inside the block as a map; resolved
// kind then agent, a key the agent sets is the agent's and the rest stay
// the kind's.
//
// What it costs when this fails: an agent's own permission mode is lost
// under its kind's, or a finding about a runtime key names no line.
func TestRuntimeBlocks(t *testing.T) {
	kind := runtimeOf(t, "kind", "kinds/builder.toml", readFixture(t, "runtime-block.toml"))
	agent := runtimeOf(t, "agent", "agents/builder-2.toml", []byte("[runtime.claude]\npermission_mode = \"bypassPermissions\"\nremote_control = false\n"))
	k := func(line int) Source { return Source{Level: "kind", File: "kinds/builder.toml", Line: line} }
	a := func(line int) Source { return Source{Level: "agent", File: "agents/builder-2.toml", Line: line} }
	wantKind := Runtime{Blocks: map[string]Block{"claude": {
		Runtime: "claude", At: k(4),
		Keys: map[string]any{
			"permission_mode": "acceptEdits", "plugins": []any{"plugins/review", "plugins/ship"}, "chrome": true,
			"env": map[string]any{"SHOP_MODE": "strict"},
		},
		Sources: map[string]Source{"permission_mode": k(5), "plugins": k(6), "chrome": k(10), "env": k(12)},
	}}}
	if !reflect.DeepEqual(kind, wantKind) {
		t.Errorf("the kind's block:\n%+v\nwant\n%+v", kind, wantKind)
	}
	wantAgent := Runtime{Blocks: map[string]Block{"claude": {
		Runtime: "claude", At: a(1),
		Keys:    map[string]any{"permission_mode": "bypassPermissions", "remote_control": false},
		Sources: map[string]Source{"permission_mode": a(2), "remote_control": a(3)},
	}}}
	if !reflect.DeepEqual(agent, wantAgent) {
		t.Errorf("the agent's block:\n%+v\nwant\n%+v", agent, wantAgent)
	}
	got := Resolve(Runtime{}, kind, agent).Blocks["claude"]
	want := Block{
		Runtime: "claude", At: a(1),
		Keys: map[string]any{
			"permission_mode": "bypassPermissions", "plugins": []any{"plugins/review", "plugins/ship"}, "chrome": true,
			"env": map[string]any{"SHOP_MODE": "strict"}, "remote_control": false,
		},
		Sources: map[string]Source{"permission_mode": a(2), "plugins": k(6), "chrome": k(10), "env": k(12), "remote_control": a(3)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("resolved kind then agent:\n%+v\nwant\n%+v", got, want)
	}
}

// A file with the old runtime = "claude" and a [runtime] or
// [runtime.claude] table is one finding at the plain key's line, naming the
// table's line and the fix, never TOML's own error; either alone is read.
//
// What it costs when this fails: a person who adds [runtime.claude] to an
// old roster reads "key runtime is already defined" and not what to write.
func TestRuntimeBlockClash(t *testing.T) {
	for _, c := range []struct {
		name string
		src  []byte
		text string
	}{
		{"[runtime.claude]", readFixture(t, "runtime-clash.toml"),
			`runtime = "claude" and the [runtime] table at line 5 can't both be set: write [runtime] use = "claude" and take out runtime = "claude"`},
		{"[runtime]", []byte("runtime = \"claude\"  # the old way\n\n[runtime]\nuse = \"claude\"\n"),
			`runtime = "claude" and the [runtime] table at line 3 can't both be set: write [runtime] use = "claude" and take out runtime = "claude"`},
	} {
		r, finds, err := RuntimeBlocks("project", "skein.toml", c.src)
		if err != nil {
			t.Errorf("%s: an error, not a finding: %v", c.name, err)
			continue
		}
		want := []Finding{{At: Source{Level: "project", File: "skein.toml", Line: lineOfPlain(c.src)}, Key: "runtime", Text: c.text}}
		if !reflect.DeepEqual(finds, want) || r.Use != "" || len(r.Blocks) != 0 {
			t.Errorf("%s: %v, %+v\nwant %v", c.name, finds, r, want)
		}
	}
	if r := runtimeOf(t, "project", "skein.toml", []byte("project = \"acme\"\nruntime = \"claude\"\n")); r.Use != "claude" || r.UseAt.Line != 2 {
		t.Errorf("the old plain runtime alone: %+v", r)
	}
	if r := runtimeOf(t, "project", "skein.toml", []byte("[agents.hub]\nruntime = \"claude\"\n\n[runtime.claude]\nchrome = true\n")); len(r.Blocks) != 1 {
		t.Errorf("a runtime key inside another table is no clash: %+v", r)
	}
}

// lineOfPlain is the line of the first top-level runtime = in src.
func lineOfPlain(src []byte) int {
	for i, l := range strings.Split(string(src), "\n") {
		if strings.HasPrefix(l, "runtime =") {
			return i + 1
		}
	}
	return 0
}

// [runtime] use = "codex" with a [runtime.codex] table is read as the
// runtime the file uses, with its block kept and no block for any other
// runtime; use is [runtime]'s, never a key of a block. A key of [runtime]
// that is not use is a finding naming its line.
//
// What it costs when this fails: a Codex project runs as a Claude one, or
// "use" reaches Claude's CheckBlock as an unknown key of its own.
func TestRuntimeUse(t *testing.T) {
	src := []byte("project = \"acme\"\n\n[runtime]\nuse = \"codex\"\n\n[runtime.codex]\napproval_mode = \"never\"\nsandbox = \"workspace-write\"\n")
	r := runtimeOf(t, "project", "skein.toml", src)
	p := func(line int) Source { return Source{Level: "project", File: "skein.toml", Line: line} }
	want := Runtime{Use: "codex", UseAt: p(4), Blocks: map[string]Block{"codex": {
		Runtime: "codex", At: p(6),
		Keys:    map[string]any{"approval_mode": "never", "sandbox": "workspace-write"},
		Sources: map[string]Source{"approval_mode": p(7), "sandbox": p(8)},
	}}}
	if !reflect.DeepEqual(r, want) {
		t.Errorf("use = codex:\n%+v\nwant\n%+v", r, want)
	}
	if res := Resolve(r, runtimeOf(t, "agent", "agents/hub.toml", []byte("[runtime.codex]\nsandbox = \"read-only\"\n"))); res.Use != "codex" || res.UseAt != p(4) || res.Blocks["codex"].Keys["sandbox"] != "read-only" {
		t.Errorf("resolved, the project's use stands and the agent's key wins: %+v", res)
	}
	_, finds, err := RuntimeBlocks("project", "skein.toml", []byte("[runtime]\nuse = \"codex\"\nmodel = \"gpt\"\n"))
	if err != nil || len(finds) != 1 || finds[0].At.Line != 3 || !strings.Contains(finds[0].Text, "not model") {
		t.Errorf("a key of [runtime] that is not use: %v %v", err, finds)
	}
}
