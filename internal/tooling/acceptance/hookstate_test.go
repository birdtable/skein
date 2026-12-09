//go:build cgo

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// An agent's state is its hook events' first,
// as R5 says. A prompt the hook records shows as working in status --json,
// read from a running skein-engine that does not own the fleet, and in the
// view's snapshot, from source hook, while Claude's own list still says
// idle. With the Engine stopped and the spool removed both fall back to the
// list, and with the list unread to the records, and say which.
//
// What it costs when this fails: status and the view show the list's word,
// which lags the session, and the hooks skein installs in every session are
// written and never read.
func TestAHookEventsStateShowsFirstAndFallsBackToTheListThenTheRecords(t *testing.T) {
	t.Parallel()
	dir, env, run := ungrown(t)
	stop := enginetest.Start(t, dir, env)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	ops := t.TempDir()
	const sid = "dddddddd-2222-4222-8222-222222222222"
	home := env["CLAUDE_CONFIG_DIR"]
	session := fmt.Sprintf(`{"sessionId":%q,"pid":%d,"cwd":%q,"name":"ops","kind":"interactive","status":"idle","startedAt":1}`, sid, os.Getpid(), ops)
	if err := os.WriteFile(filepath.Join(home, "fake-agents.json"), []byte("["+session+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("adopt", "ops", "--as", "builder", "--dir", "--apply"); r.Code != 0 {
		t.Fatalf("adopt: exit %d:\n%s", r.Code, r.Out())
	}
	builder := func(step string) (string, string) {
		t.Helper()
		r := run("status", "--json")
		var s struct {
			Agents []struct{ Name, State, Source string }
		}
		if err := json.Unmarshal([]byte(r.Stdout), &s); err != nil {
			t.Fatalf("%s: status --json: exit %d: %v\n%s", step, r.Code, err, r.Out())
		}
		for _, a := range s.Agents {
			if a.Name == "builder" {
				return a.State, a.Source
			}
		}
		t.Fatalf("%s: no builder in %s", step, r.Stdout)
		return "", ""
	}
	if st, src := builder("before the hook"); st != "idle" || src != "list" {
		t.Errorf("before any hook event: %s from %q, want idle from the list", st, src)
	}

	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()

	hook := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder"}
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
	if st, src := snapshotState(t, dir, env); st != "working" || src != "hook" {
		t.Errorf("the view, after the hook: %s from %q, want working from the hook", st, src)
	}

	stop() // its rows would still say working
	if err := os.RemoveAll(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "events")); err != nil {
		t.Fatal(err)
	}
	if st, src := builder("no Engine"); st != "idle" || src != "list" {
		t.Errorf("with the Engine stopped: %s from %q, want idle from the list", st, src)
	}
	// the registry is a row of the Engine's database: with it stopped the
	// view cannot say which projects there are, and says so (R5), never an
	// empty list
	if said := snapshotRefused(t, dir, env); !strings.Contains(said, "does not answer") {
		t.Errorf("the view, with the Engine stopped: %q, want the registry unread, naming the Engine", said)
	}

	if said := homeAnswer(t, dir, env); !strings.Contains(said, "the project registry") || !strings.Contains(said, "does not answer") {
		t.Errorf("the view's home, with the Engine stopped: %q, want a 200 whose unread names the registry and the Engine", said)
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

// snapshotRefused is what the view's snapshot of tidy answers with when it
// cannot read the registry: its error, once it answers at all.
func snapshotRefused(t *testing.T, dir string, env map[string]string) string {
	t.Helper()
	addr := freeAddr(t)
	p := clitest.Start(t, dir, env, "engine", "web", "--addr", addr)
	defer p.Stop()
	for range 200 {
		resp, err := http.Get("http://" + addr + "/api/v1/p/tidy/snapshot") //nolint:noctx // the binary under test, on loopback
		if err == nil {
			raw, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return string(raw)
			}
			t.Fatalf("the view answered a snapshot with no Engine to read the registry from:\n%s", raw)
		}
		<-time.After(50 * time.Millisecond)
	}
	t.Fatalf("the view never answered:\n%s", p.Out())
	return ""
}

// homeAnswer is the view's home with the registry unread: its body, once it
// answers 200, so the page still answers with the projects unread.
func homeAnswer(t *testing.T, dir string, env map[string]string) string {
	t.Helper()
	addr := freeAddr(t)
	p := clitest.Start(t, dir, env, "engine", "web", "--addr", addr)
	defer p.Stop()
	for range 200 {
		resp, err := http.Get("http://" + addr + "/api/v1/projects") //nolint:noctx // the binary under test, on loopback
		if err == nil {
			raw, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("the view's home answered %d, want 200 with the registry unread:\n%s", resp.StatusCode, raw)
			}
			return string(raw)
		}
		<-time.After(50 * time.Millisecond)
	}
	t.Fatalf("the view never answered:\n%s", p.Out())
	return ""
}

// snapshotState is builder's state in the view's snapshot of tidy, and the
// source it names, from a view started in dir and stopped.
func snapshotState(t *testing.T, dir string, env map[string]string) (string, string) {
	t.Helper()
	addr := freeAddr(t)
	p := clitest.Start(t, dir, env, "engine", "web", "--addr", addr) // Skein Web, as the Engine serves it
	defer p.Stop()
	var snap struct {
		Agents []struct {
			Name, State string
			Source      *string `json:"stateSource"`
		} `json:"agents"`
	}
	for i := 0; ; i++ {
		resp, err := http.Get("http://" + addr + "/api/v1/p/tidy/snapshot") //nolint:noctx // the binary under test, on loopback
		if err == nil {
			err = json.NewDecoder(resp.Body).Decode(&snap)
			_ = resp.Body.Close()
			if err == nil && resp.StatusCode == http.StatusOK {
				break
			}
		}
		if i > 200 {
			t.Fatalf("the view never answered the snapshot: %v\n%s", err, p.Out())
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, a := range snap.Agents {
		if a.Name == "builder" {
			src := ""
			if a.Source != nil {
				src = *a.Source
			}
			return a.State, src
		}
	}
	t.Fatalf("no builder in the snapshot: %+v", snap.Agents)
	return "", ""
}
