package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
)

// A guard's question is answered over the folders the fleet's environment
// names, not the engine's own: a registry only the fleet has is the one read.
//
// What it costs when this fails: the engine finds no roster where the
// session has one, and refuses a tool call for nothing.
func TestAQuestionIsReadWithTheFleetsEnvironment(t *testing.T) {
	t.Parallel()
	own, theirs := testkit.ShortDir(t), testkit.ShortDir(t)
	state := filepath.Join(theirs, "s")
	if err := os.MkdirAll(filepath.Join(state, "skein"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "skein", registry.FileName), []byte("not toml ["), 0o600); err != nil {
		t.Fatal(err)
	}
	ask := spec.HookAsk{ID: "q1", Runtime: "claude", Event: "PreToolUse", Guard: "ask",
		Caller:  spec.HookCaller{Project: "acme", Agent: "builder-2", LaunchContract: "2"},
		Payload: []byte(`{"hook_event_name":"PreToolUse","session_id":"s-1","tool_name":"AskUserQuestion","tool_input":{}}`)}
	getenv := func(k string) string { return map[string]string{"HOME": own}[k] }

	a, err := decide(getenv)(t.Context(), ask, spec.Fleet{Name: "acme", Env: map[string]string{"XDG_STATE_HOME": state}},
		func(context.Context, spec.SpoolEvent, []byte) error { return nil })
	if err != nil || !strings.Contains(a.Reason, state) {
		t.Errorf("the answer is %+v (%v), want a refusal naming the registry under %s", a, err, state)
	}
}
