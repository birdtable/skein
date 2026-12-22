package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
)

// A guard's question is answered over the folders the fleet's environment
// names, not the engine's own: a registry only the fleet has is the one read.
//
// What it costs when this fails: the engine finds no roster where the
// session has one, and refuses a tool call for nothing.
func TestAQuestionIsReadWithTheFleetsEnvironment(t *testing.T) {
	t.Parallel()
	own, theirs := testkit.ShortDir(t), testkit.ShortDir(t)
	fleetEnv := map[string]string{"XDG_STATE_HOME": filepath.Join(theirs, "s")}
	if local, named := homeHere(theirs)["LOCALAPPDATA"]; named {
		fleetEnv["LOCALAPPDATA"] = local // where no XDG variable is read, this one names the fleet's folders
	}
	state := filepath.Dir(stateIn(t, theirs)) // the folder skein's state folder is in, the fleet's alone
	projectfake.At(stateIn(t, theirs)).(*projectfake.Projects).Down = errors.New("no Engine answers")
	ask := spec.HookAsk{ID: "q1", Runtime: "claude", Event: "PreToolUse", Guard: "ask",
		Caller:  spec.HookCaller{Project: "acme", Agent: "builder-2", LaunchContract: "2"},
		Payload: []byte(`{"hook_event_name":"PreToolUse","session_id":"s-1","tool_name":"AskUserQuestion","tool_input":{}}`)}
	ownEnv := placed(map[string]string{"HOME": own})
	getenv := func(k string) string { return ownEnv[k] }

	a, err := decide(getenv, "/opt/acme/skein")(t.Context(), ask, spec.Fleet{Name: "acme", Env: fleetEnv},
		func(context.Context, spec.SpoolEvent, []byte) error { return nil }, nil)
	if err != nil || !strings.Contains(a.Reason, state) {
		t.Errorf("the answer is %+v (%v), want a refusal naming the registry under %s", a, err, state)
	}
}

// A tool call's own question is answered by the engine, and its job-slot
// refusal names the skein beside the engine, never the engine's program; a
// delivery to a watched file is left to the hook, which stands as itself.
//
// What it costs when this fails: an agent is told to run its tests through a
// program that has no job command.
func TestAToolCallsJobRefusalNamesSkein(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	cfg := filepath.Join(home, "c")
	env := placed(map[string]string{"HOME": home, "XDG_CONFIG_HOME": cfg, "XDG_STATE_HOME": filepath.Join(home, "s")})
	conf := foldersIn(t, env).Config // $XDG_CONFIG_HOME/skein where that variable is read
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "machine.toml"), []byte("[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(npm test *)\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ask := spec.HookAsk{ID: "q1", Runtime: "claude", Event: "PreToolUse",
		Caller:  spec.HookCaller{Project: "acme", Agent: "builder-2", LaunchContract: "2"},
		Payload: []byte(`{"hook_event_name":"PreToolUse","session_id":"s-1","tool_name":"Bash","tool_input":{"command":"npm test --ci"}}`)}
	decided := decide(func(k string) string { return env[k] }, "/opt/acme/skein")
	put := func(context.Context, spec.SpoolEvent, []byte) error { return nil }

	a, err := decided(t.Context(), ask, spec.Fleet{Name: "acme"}, put, nil)
	if out := string(a.Stdout); err != nil || !strings.Contains(out, "/opt/acme/skein job heavy-test") {
		t.Errorf("the answer is %q (%v), want a refusal naming /opt/acme/skein job heavy-test", out, err)
	}
	ask.Event = "FileChanged"
	if _, err := decided(t.Context(), ask, spec.Fleet{Name: "acme"}, put, nil); !errors.Is(err, door.ErrHooksOwn) {
		t.Errorf("a watched file's change: %v, want it left to the hook", err)
	}
}
