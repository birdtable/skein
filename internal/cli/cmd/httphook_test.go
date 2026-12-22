package cmd

import (
	"cmp"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/facts/hooktoken"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Where machine.toml names the http hook's port and the Engine answers at
// it, a start passes the plugin that asks there, and the session's token is
// in its settings file and in no other file of skein's, nor on the
// launcher's command line. Where the Engine does not answer there yet, or
// one that was killed did, the start goes ahead on the hook program, with no
// token, and says why.
//
// What it costs when this fails: another account reads a session's token off
// a command line, or is handed it at a port a killed Engine left, and speaks
// to the Engine as that agent; or setting the port before the Engine starts
// again leaves every new session refused.
func TestAStartKeepsItsHookTokenInItsSettingsFile(t *testing.T) {
	for name, x := range map[string]struct {
		served int
		engine error
	}{"served": {served: 48417}, "not served yet": {}, "served by an Engine that was killed": {served: 48417, engine: spec.ErrEngineDown}} {
		over := x.served != 0 && x.engine == nil
		t.Run(name, func(t *testing.T) {
			t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows keeps skein's folders: each case its own, as newProject's XDG ones
			p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 1

[agents]
hub = { kind = "lead", repo = "me/acme" }
`)
			p.worktree(t, "hub")
			t.Setenv("FAKE_CLAUDE_VERSION", "2.1.355")
			swap(t, &EngineAnswering, func(context.Context, string) (int, error) { return os.Getpid(), x.engine })
			d := envDirs(t)
			if err := os.MkdirAll(d.Config, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(d.Config, "machine.toml"), []byte("[engine]\nhttp_hook = 48417\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			key, err := hooktoken.Key(d.State)
			if err != nil {
				t.Fatal(err)
			}
			if err := hooktoken.Serving(d.State, x.served); err != nil {
				t.Fatal(err)
			}
			dryRun(t, false)
			out, code := capture(t, func() int { return Up(d, PlanOptions{File: p.file}) })
			if code != 0 || strings.Join(p.starts(), " ") != "hub" {
				t.Fatalf("up: exit %d %v\n%s", code, p.starts(), out)
			}
			sd, err := agentState(d, "acme", "hub")
			if err != nil {
				t.Fatal(err)
			}
			settings := filepath.Join(sd, "settings.json")
			b, err := os.ReadFile(settings)
			var s struct {
				Env map[string]string `json:"env"`
			}
			if err != nil || json.Unmarshal(b, &s) != nil {
				t.Fatalf("the settings file did not read: %v", err)
			}
			token := s.Env[spec.EnvHookToken]
			if !over {
				if token != "" || !strings.Contains(out, "asks the Engine by the hook program") {
					t.Errorf("not served: a token was given: %v; it said\n%s", token != "", out)
				}
			} else if c, err := hooktoken.Caller(key, token); err != nil || c != hookProgramsCaller(s.Env, p.fake.Started["hub"].Env) {
				t.Errorf("the token names %+v, %v; the hook program would send %+v", c, err, hookProgramsCaller(s.Env, p.fake.Started["hub"].Env))
			}
			c := p.fake.Started["hub"]
			line := strings.Join(c.Argv, " ")
			for k, v := range c.Env {
				line += " " + k + "=" + v
			}
			if strings.Contains(line, hooktoken.Prefix) || strings.Contains(line, spec.EnvHookToken) {
				t.Error("the launcher was handed the session's token, which its command line shows")
			}
			if got := strings.Contains(line, "claude.http"); got != over {
				t.Errorf("it starts with the plugin that asks over http: %v, want %v", got, over)
			}
			noHookTokenBut(t, settings)
		})
	}
}

// hookProgramsCaller is who the hook program of a session started with
// these environments would say is asking: the token names the same.
func hookProgramsCaller(settings, launch map[string]string) spec.HookCaller {
	return hookask.EnvFrom(func(name string) string { return cmp.Or(launch[name], settings[name]) }).Caller()
}

// noHookTokenBut fails t for each file of skein's state, but settings, that
// holds a hook token.
func noHookTokenBut(t *testing.T, settings string) {
	t.Helper()
	followed, err := filepath.EvalSymlinks(settings) // one of the roots is walked with its links followed
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range stateRoot(t) {
		err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
			if err != nil || !e.Type().IsRegular() {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if path != settings && path != followed && strings.Contains(string(b), hooktoken.Prefix) {
				t.Errorf("%s holds a hook token", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
