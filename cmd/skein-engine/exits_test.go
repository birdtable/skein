//go:build cgo

package main

import (
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The engine run whole keeps an agent as stopped once the process its
// session runs in is killed, by the system's notice: no worker makes a
// round here, and no hook says the session ended.
//
// What it costs when this fails: an agent that crashed holds its place
// under the cap, and is sent notes it can't take, until the next round.
func TestTheEngineKeepsAKilledSessionsAgentAsStopped(t *testing.T) {
	t.Parallel()
	_, getenv, stop := engineUp(t)
	c := engineclient.AtSocket(stateIn(t, getenv(appdirs.HomeVar)))
	session := exec.CommandContext(t.Context(), "sleep", "60")
	if err := session.Start(); err != nil {
		t.Fatalf("start sleep, the session's process: %v", err)
	}
	killed := false
	kill := func() {
		if !killed {
			killed = true
			_ = session.Process.Kill()
			_ = session.Wait()
		}
	}
	defer kill()
	pid := session.Process.Pid
	start, err := proc.Start(pid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Own(t.Context(), spec.Fleet{Name: "acme", File: filepath.Join(getenv(appdirs.HomeVar), "skein.toml")}); err != nil {
		t.Fatalf("own acme: %v", err)
	}
	at := time.Now().Add(-time.Minute)
	if err := c.PutAgentState(t.Context(), spec.AgentState{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentRunning,
		Session: "s-1", Launcher: "tmux", Since: at, Seen: at}); err != nil {
		t.Fatalf("put builder-2's row: %v", err)
	}
	if err := c.PutBinding(t.Context(), spec.Binding{Project: "acme", Agent: "builder-2", SessionID: "s-1", PID: &pid, PIDStart: start, At: at}); err != nil {
		t.Fatalf("bind builder-2: %v", err)
	}
	state := func() string {
		t.Helper()
		rows, err := c.AgentStates(t.Context(), "acme")
		if err != nil || len(rows) != 1 {
			t.Fatalf("acme's rows: %+v %v, want builder-2's", rows, err)
		}
		return rows[0].State
	}
	time.Sleep(200 * time.Millisecond) //nolint:forbidigo // long enough for a wrong end to be kept: nothing signals an end that was not
	if got := state(); got != spec.AgentRunning {
		t.Fatalf("builder-2 is %s while its process runs", got)
	}
	kill()
	for limit := time.Now().Add(10 * time.Second); state() != spec.AgentStopped; time.Sleep(20 * time.Millisecond) { //nolint:forbidigo // sleep-polls: waits on a real child process, which synctest can't hold
		if time.Now().After(limit) {
			t.Fatal("builder-2 is still running 10 s after its process was killed")
		}
	}
	if code := stop(); code != 0 {
		t.Errorf("the engine exited %d, want 0", code)
	}
}
