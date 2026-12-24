//go:build cgo

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// An agent's state is its hook events' first,
// as R5 says. A prompt the hook records shows as working in status --json,
// read from a running skein-engine that does not own the fleet, from
// source hook, while Claude's own list still says idle. With the Engine
// stopped and the spool removed it falls back to the list, and with the
// list unread to the records, and says which.
//
// What it costs when this fails: status shows the list's word,
// which lags the session, and the hooks skein installs in every session are
// written and never read.
func TestAHookEventsStateShowsFirstAndFallsBackToTheListThenTheRecords(t *testing.T) {
	t.Parallel()
	dir, env, run := ungrown(t)
	stop := enginetest.Start(t, dir, env)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	ops := t.TempDir()
	const sid = "dddddddd-2222-4222-8222-222222222222"
	home := env["CLAUDE_CONFIG_DIR"]
	session := fmt.Sprintf(`{"sessionId":%q,"pid":%d,"cwd":%q,"name":"ops","kind":"interactive","status":"idle","startedAt":1}`, sid, os.Getpid(), ops)
	if err := os.WriteFile(filepath.Join(home, "fake-agents.json"), []byte("["+session+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("agent", "import", "ops", "--as", "builder-1", "--dir", "--apply"); r.Code != 0 {
		t.Fatalf("adopt: exit %d:\n%s", r.Code, r.Out())
	}
	builder := func(step string) (string, string) {
		t.Helper()
		r := run("fleet", "show", "--json")
		var s struct {
			Agents []struct{ Name, State, Source string }
		}
		if err := json.Unmarshal([]byte(r.Stdout), &s); err != nil {
			t.Fatalf("%s: status --json: exit %d: %v\n%s", step, r.Code, err, r.Out())
		}
		for _, a := range s.Agents {
			if a.Name == "builder-1" {
				return a.State, a.Source
			}
		}
		t.Fatalf("%s: no builder-1 in %s", step, r.Stdout)
		return "", ""
	}
	if st, src := builder("before the hook"); st != "idle" || src != "list" {
		t.Errorf("before any hook event: %s from %q, want idle from the list", st, src)
	}

	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	hook := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder-1"}
	for k, v := range env {
		hook[k] = v
	}
	in := fmt.Sprintf(`{"session_id": %q, "cwd": %q, "hook_event_name": "UserPromptSubmit", "prompt": "go"}`, sid, ops)
	// a hook drops a row it can't send in time, as the first of a fleet may be
	// while its database is made, so the prompt is recorded until one is read
	for {
		if r := clitest.RunStdin(t, t.TempDir(), hook, in, "hook", "claude", "UserPromptSubmit"); r.Code != 0 {
			t.Fatalf("the hook: exit %d:\n%s", r.Code, r.Out())
		}
		st, src := builder("after the hook")
		if st == "working" && src == "hook" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("after a prompt the hook recorded: %s from %q, want working from the hook", st, src)
		case <-time.After(200 * time.Millisecond):
		}
	}
	stop() // its rows would still say working
	if err := os.RemoveAll(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "events")); err != nil {
		t.Fatal(err)
	}
	if st, src := builder("no Engine"); st != "idle" || src != "list" {
		t.Errorf("with the Engine stopped: %s from %q, want idle from the list", st, src)
	}
	listFailsRecordStays(t, home, sid, ops)
	if st, src := builder("no list"); st != "idle" || src != "record" {
		t.Errorf("with the list unread: %s from %q, want idle from the records", st, src)
	}
}

// listFailsRecordStays makes the fake claude's list fail, and leaves the
// session's record in its place, for this process, so it reads as alive.
func listFailsRecordStays(t *testing.T, home, sid, cwd string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(home, "fake-mode"), []byte("fail"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	record := fmt.Sprintf(`{"sessionId":%q,"pid":%d,"cwd":%q,"name":"ops","kind":"interactive","status":"idle","startedAt":1,"statusUpdatedAt":1}`, sid, os.Getpid(), cwd)
	if err := os.WriteFile(filepath.Join(home, "sessions", fmt.Sprintf("%d.json", os.Getpid())), []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
}
