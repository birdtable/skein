package clitest

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// ClaudeHooks plays Claude's FileChanged hook for every agent of project on
// the machine env names, until the returned stop: a stand-down request that
// appears is read and delivered through the binary's own hook, as skein's
// plugin has Claude run it (D7, C-1).
func ClaudeHooks(t *testing.T, env map[string]string, project string) (stop func()) {
	t.Helper()
	return ClaudeHooksAt(t, Binary(t), env, project)
}

// ClaudeHooksAt is ClaudeHooks through bin, a copy of skein in a folder of its
// own: another release's, where the Engine that runs is that release's.
func ClaudeHooksAt(t *testing.T, bin string, env map[string]string, project string) (stop func()) {
	t.Helper()
	done := make(chan struct{})
	state := Dirs(t, env).State
	var wg sync.WaitGroup
	wg.Go(func() {
		told := map[string]bool{}
		for {
			select {
			case <-done:
				return
			case <-time.After(50 * time.Millisecond):
			}
			reqs, err := filepath.Glob(filepath.Join(state, project, "agents", "*", "standdown"))
			if err != nil {
				t.Errorf("the stand-down requests: %v", err)
				return
			}
			for _, p := range reqs {
				b, err := os.ReadFile(p) //nolint:gosec // the case's own state folder
				var r struct{ Session, Nonce string }
				if err != nil || json.Unmarshal(b, &r) != nil || told[r.Nonce] {
					continue
				}
				told[r.Nonce] = true
				e := maps.Clone(env)
				e["SKEIN_FLEET"], e["SKEIN_AGENT"] = project, filepath.Base(filepath.Dir(p))
				RunAtStdin(t, bin, t.TempDir(), e, `{"session_id": "`+r.Session+`", "file_path": "`+p+`", "hook_event_name": "FileChanged"}`, "hook", "claude", "FileChanged")
			}
		}
	})
	return func() { close(done); wg.Wait() }
}
