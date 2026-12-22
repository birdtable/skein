package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// With HTTP set, every tool call's entry is an http hook that names the
// token's variable, never a token, and refuses where no answer comes; every
// other event still runs the hook program; and a plugin without it holds no
// http hook at all.
//
// What it costs when this fails: with the Engine down a tool call goes
// through unjudged, or an event that should be kept for later is lost.
func TestOnlyAToolCallsEntriesAskOverHTTP(t *testing.T) {
	t.Parallel()
	s := hook.Plugin(filepath.Join(isolate.TempDir(t), "skein"))
	plain, err := HooksJSON(s)
	if err != nil || strings.Contains(string(plain), "http") {
		t.Fatalf("a plugin with the option off holds an http hook, or none was made: %v", err)
	}
	s.HTTP = &spec.PluginHTTP{URL: spec.HookPortURL(48417), TokenVar: spec.EnvHookToken}
	b, err := HooksJSON(s)
	if err != nil {
		t.Fatal(err)
	}
	var h hooksFile
	if err := json.Unmarshal(b, &h); err != nil {
		t.Fatal(err)
	}
	urls := map[string]bool{}
	for ev, groups := range h.Hooks {
		for _, g := range groups {
			for _, e := range g.Hooks {
				if ev != eventPreToolUse {
					if e.Type != "command" || e.URL != "" || e.OnFailure != "" {
						t.Errorf("%s asks over http: %+v", ev, e)
					}
					continue
				}
				urls[e.URL] = true
				if e.Type != "http" || e.Command != "" || e.OnFailure != "block" || e.Timeout <= 0 ||
					e.Headers["Authorization"] != "Bearer $SKEIN_HOOK_TOKEN" || len(e.AllowedEnv) != 1 || e.AllowedEnv[0] != spec.EnvHookToken {
					t.Errorf("a tool call's entry is %+v", e)
				}
			}
		}
	}
	for _, want := range []string{"/hook/PreToolUse", "/hook/PreToolUse/gate", "/hook/PreToolUse/ask"} {
		if !urls["http://127.0.0.1:48417"+want] {
			t.Errorf("no entry asks at %s: %v", want, urls)
		}
	}
}

// A session asks over http only where its Claude refuses on a failed hook
// and none of its settings files, the folder's and the home's, has a Bash
// sandbox on, limits http hooks, or can't be read.
//
// What it costs when this fails: an older Claude lets every tool call
// through while the Engine is down, or a session whose sandbox or settings
// stop the hook has every tool call refused.
func TestASessionAsksOverHTTPOnlyWhereItsClaudeAndSettingsAllow(t *testing.T) {
	t.Parallel()
	for v, ok := range map[string]bool{"2.1.295": true, "2.1.296-rc.1": true, "2.2.0": true, "3.0.0": true, "2.1.355": true,
		"2.1.294": false, "2.1.295-rc.1": false, "2.0.999": false, "1.9.999": false, "": false, "2.1": false, "2.x.300": false} {
		if err := (Plugin{}).AsksOverHTTP(v, "", isolate.TempDir(t), ""); (err == nil) != ok {
			t.Errorf("version %q: %v, want allowed: %v", v, err, ok)
		}
	}
	for body, ok := range map[string]bool{`{}`: true, `{"sandbox":{"enabled":false}}`: true, `{"model":"opus"}`: true,
		`{"sandbox":{"enabled":true}}`: false, `{"allowedHttpHookUrls":[]}`: false, `{"httpHookAllowedEnvVars":["X"]}`: false, `{torn`: false} {
		for _, at := range []string{"home/settings.json", "dir/.claude/settings.json", "dir/.claude/settings.local.json"} {
			root := isolate.TempDir(t)
			file := filepath.Join(root, filepath.FromSlash(at))
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			err := (Plugin{}).AsksOverHTTP("2.1.355", "", filepath.Join(root, "home"), filepath.Join(root, "dir"))
			if (err == nil) != ok {
				t.Errorf("%s in %s: %v, want allowed: %v", body, at, err, ok)
			}
		}
	}
	if err := (Plugin{}).AsksOverHTTP("2.1.355", "", "", ""); err == nil {
		t.Error("an unread config home was taken as allowing it")
	}
}
