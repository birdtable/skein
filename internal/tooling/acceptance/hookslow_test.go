package acceptance

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// slowAt makes state's Engine one that is up and answers nothing: this
// process holds the Engine's lock, its note naming it, and listens where
// state's record says the Engine's socket is, taking every call and
// answering none until t ends. A system with no Unix socket ends the test.
func slowAt(t *testing.T, state string) {
	t.Helper()
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(state, spec.EngineLockName)
	l, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() })
	if err := l.Note(nil); err != nil {
		t.Fatal(err)
	}
	addr := filepath.Join(testkit.ShortDir(t), spec.EngineSocketName)
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", addr)
	if err != nil {
		t.Skipf("no Unix socket here: %v", err) //nolint:forbidigo // tests.admission.5: Windows has no Unix socket, and the Engine none there
	}
	if err := door.Record(state, addr); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err == nil {
				mu.Lock()
				held = append(held, c)
				mu.Unlock()
			}
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			_ = c.Close()
		}
	})
}

// A fleet's 31 agents' tool calls, each its own hook process started at
// once, are none refused while the Engine is up and answers nothing: each
// hook answers alone. Their times are logged; the load is the machine's own,
// never raised by the test.
//
// What it costs when this fails: under load every agent's tool calls are
// refused as if the Engine were down, and people restart an Engine that was up.
func TestThirtyOneToolCallsAtOnceAreNoneRefusedWhileTheEngineIsSlow(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the socket's path is held to its length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	folder := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder")
	pushed(t, folder)
	slowAt(t, filepath.Join(env["XDG_STATE_HOME"], "skein"))
	agent := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder", "SKEIN_ROSTER": filepath.Join(dir, "skein.toml"), "CLAUDE_PID": ""} // builder's session, as skein starts it
	maps.Copy(agent, env)
	clitest.Binary(t) // built once, before the askers start

	const askers = 31
	got := make([]clitest.Result, askers)
	took := make([]time.Duration, askers)
	var wg sync.WaitGroup
	for i := range askers {
		wg.Go(func() {
			call := fmt.Sprintf(`{"session_id":"0f1e2d3c-4b5a-4968-8776-6554433221%02d","cwd":%q,"hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"toolu_%d","tool_input":{"command":"ls %d"}}`, i, folder, i, i)
			began := time.Now()
			got[i] = clitest.RunStdin(t, folder, agent, call, "hook", "claude", "PreToolUse")
			took[i] = time.Since(began)
		})
	}
	wg.Wait()
	for i, r := range got {
		if r.Code != 0 || strings.Contains(r.Stdout, "deny") || r.Stderr != "" {
			t.Errorf("asker %d refused while the Engine was up: exit %d:\n%s", i, r.Code, r.Out())
		}
	}
	slices.Sort(took)
	t.Logf("%d hooks at once: fastest %s, median %s, slowest %s", askers, took[0].Round(time.Millisecond), took[askers/2].Round(time.Millisecond), took[askers-1].Round(time.Millisecond))
}
