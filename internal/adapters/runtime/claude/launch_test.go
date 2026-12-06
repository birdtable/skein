package claude

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The argv golden: an effective config's every launch flag in one
// line, the strict MCP set beside its file, every plugin after skein's
// own, and a resume that carries them all again, since Claude restores
// none of a launch's flags on resume. bypassPermissions is passed like any
// other mode.
//
// What it costs when this fails: an agent gets every MCP server on the
// machine (F2), a permission mode nobody chose, or a resume that forgets
// its limits.
func TestTheLaunchLineCarriesTheEffectiveConfig(t *testing.T) {
	c := &Claude{}
	s := spec.StartSpec{Project: "acme", Agent: "web-builder", Kind: "builder", Config: "0123456789ab", SessionID: sid,
		Name: "web-builder", Model: "sonnet", Effort: "medium", Context: 200_000, RemoteControl: true,
		Mode: "acceptEdits", AddDirs: []string{"/w/shared"}, PluginDir: "/s/plugin", Plugins: []string{"/p/browser"},
		MCPConfig: "/s/mcp.json", Settings: "/s/settings.json", ConfigDir: "/h/.claude-work", Prompt: "Pick up your next ticket."}
	got, err := c.Start(s)
	if err != nil {
		t.Fatal(err)
	}
	flags := " --name=web-builder --model sonnet --effort medium --autocompact 200000 '--remote-control=acme · web-builder'" +
		" --permission-mode acceptEdits --add-dir /w/shared --plugin-dir /s/plugin --plugin-dir /p/browser" +
		" --mcp-config /s/mcp.json --strict-mcp-config --settings /s/settings.json"
	if line := argvLine(got.Argv); line != "claude --session-id "+sid+flags+" -- 'Pick up your next ticket.'" {
		t.Errorf("start:\n%s", line)
	}
	if got.Env["SKEIN_KIND"] != "builder" || got.Env["SKEIN_CONFIG"] != "0123456789ab" || got.Env["CLAUDE_CONFIG_DIR"] != "/h/.claude-work" {
		t.Errorf("env %v", got.Env)
	}
	r, err := c.Resume(spec.SessionRef{ID: sid}, s)
	if err != nil || argvLine(r.Argv) != "claude --resume "+sid+flags {
		t.Errorf("resume: %v\n%s", err, argvLine(r.Argv))
	}
	s.Mode = Bypass
	bypass := strings.Replace(flags, "--permission-mode acceptEdits", "--permission-mode bypassPermissions", 1)
	if got, err := c.Start(s); err != nil || argvLine(got.Argv) != "claude --session-id "+sid+bypass+" -- 'Pick up your next ticket.'" {
		t.Errorf("bypass: %v\n%s", err, argvLine(got.Argv))
	}
	if r, err := c.Resume(spec.SessionRef{ID: sid}, s); err != nil || argvLine(r.Argv) != "claude --resume "+sid+bypass {
		t.Errorf("bypass on resume: %v\n%s", err, argvLine(r.Argv))
	}
}

// The settings file is Claude's shape: permissions, env, Remote Control
// off where the roster says, connectors off under a strict MCP set.
func TestTheSettingsFileIsClaudesShape(t *testing.T) {
	b, err := SettingsFile(SettingsSpec{Allow: []string{"Bash(gh *)"}, Env: map[string]string{"SKEIN_AGENT": "hub"}, StrictMCP: true})
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if json.Unmarshal(b, &v) != nil || v["disableRemoteControl"] != true || v["disableClaudeAiConnectors"] != true ||
		v["env"].(map[string]any)["SKEIN_AGENT"] != "hub" || len(v["permissions"].(map[string]any)["deny"].([]any)) != 0 {
		t.Errorf("%s", b)
	}
	b, _ = SettingsFile(SettingsSpec{RemoteControl: true})
	if strings.Contains(string(b), "disable") || !strings.Contains(string(b), `"env": {}`) {
		t.Errorf("%s", b)
	}
}

// The MCP file holds exactly the servers named, as mcp.json defines them,
// and a name with no definition refuses.
func TestTheMCPFileHoldsTheStrictSet(t *testing.T) {
	defs, err := ParseMCPDefs([]byte(`{"mcpServers": {"github": {"command": "gh-mcp"}, "browser": {"type": "http", "url": "http://127.0.0.1:9000"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := MCPFile([]string{"github"}, defs)
	if err != nil || !strings.Contains(string(b), "gh-mcp") || strings.Contains(string(b), "browser") {
		t.Errorf("%v %s", err, b)
	}
	if b, err := MCPFile([]string{}, defs); err != nil || !strings.Contains(string(b), `"mcpServers": {}`) {
		t.Errorf("none: %v %s", err, b)
	}
	if _, err := MCPFile([]string{"slack"}, defs); err == nil || !strings.Contains(err.Error(), "slack") {
		t.Errorf("missing: %v", err)
	}
	for _, bad := range []string{`[]`, `{}`, `{"mcpServers": {"x": 3}}`, `{`} {
		if _, err := ParseMCPDefs([]byte(bad)); err == nil {
			t.Errorf("%s read", bad)
		}
	}
	if _, err := ParseMCPDefs(make([]byte, MaxMCPDefs+1)); err == nil {
		t.Error("huge")
	}
}

// ParseMCPDefs reads a person's file: it never panics, and what it keeps
// is an object per server.
func FuzzParseMCPDefs(f *testing.F) {
	f.Add([]byte(`{"mcpServers": {"github": {"command": "gh-mcp"}}}`))
	f.Add([]byte(`{"mcpServers": null}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		defs, err := ParseMCPDefs(b)
		if err != nil {
			return
		}
		for n, d := range defs {
			var obj map[string]json.RawMessage
			if json.Unmarshal(d, &obj) != nil {
				t.Fatalf("%q kept as a non-object", n)
			}
		}
	})
}
