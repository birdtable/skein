package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A fleet's env reaches the session's settings file, the narrowest level
// winning a name, and config show says which file each variable came from.
// Claude applies the settings file's env over what the session inherited,
// Bash tool included, so the fleet's AWS_PROFILE beats the operator's.
// SKEIN_CACHE_DIR is the agent's tools' caches folder, made by the start,
// outside its worktree.
//
// What it costs when this fails: a builder pushes or deploys under the
// profile the shell it was started from happened to have, or a linter's
// cache in the worktree is wiped by every install.
func TestAFleetsEnvReachesTheSettingsFileAndConfigShowNamesItsFile(t *testing.T) {
	roster := `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[defaults.env]
AWS_PROFILE = "fleet"
REGION = "eu-west-1"

[agents]
hub = { kind = "lead", repo = "me/acme" }
`
	p := newProject(t, roster)
	p.worktree(t, "hub")
	if err := os.MkdirAll(filepath.Join(filepath.Dir(p.file), "agents"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(p.file), "agents", "hub.toml"), []byte("env = { AWS_PROFILE = \"hub\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_PROFILE", "the-operators")

	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || strings.Join(p.starts(), " ") != "hub" {
		t.Fatalf("up: exit %d %v\n%s", code, p.starts(), out)
	}
	sd, _ := agentState(envDirs(t), "acme", "hub")
	b, err := os.ReadFile(filepath.Join(sd, "settings.json"))
	var s struct {
		Env map[string]string `json:"env"`
	}
	if err != nil || json.Unmarshal(b, &s) != nil {
		t.Fatalf("settings: %v\n%s", err, b)
	}
	if s.Env["AWS_PROFILE"] != "hub" || s.Env["REGION"] != "eu-west-1" || s.Env["SKEIN_AGENT"] != "hub" {
		t.Errorf("the settings file's env: %v", s.Env)
	}
	if c := s.Env["SKEIN_CACHE_DIR"]; filepath.Base(c) != "cache" || filepath.Dir(c) != filepath.Dir(sd) && filepath.Dir(c) != sd {
		t.Errorf("SKEIN_CACHE_DIR is %q, not the agent's caches folder beside %s", c, sd)
	} else if info, err := os.Stat(c); err != nil || !info.IsDir() {
		t.Errorf("the caches folder %s was not made: %v", c, err)
	}

	out, code := capture(t, func() int { return ConfigShow(envDirs(t), ConfigOptions{File: p.file, Agent: "hub"}) })
	if code != 0 || !strings.Contains(out, "env.AWS_PROFILE") || !strings.Contains(out, "agents/hub.toml:1") ||
		!strings.Contains(out, "env.REGION") || !strings.Contains(out, "skein.toml:9") {
		t.Errorf("config show: exit %d\n%s", code, out)
	}
}
