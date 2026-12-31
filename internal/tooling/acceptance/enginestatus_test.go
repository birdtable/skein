//go:build cgo

package acceptance

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// statusEngine is what `skein agent --json` says of each agent's row in
// skein-engine, and what it could not read.
type statusEngine struct {
	Agents []struct {
		Name   string `json:"name"`
		State  string `json:"state"`
		Engine *struct {
			State   string    `json:"state"`
			Machine string    `json:"machine"`
			Seen    time.Time `json:"seen"`
			Source  string    `json:"source"`
		} `json:"engine"`
	} `json:"agents"`
	Unread []string `json:"unread"`
}

// A person's status reads the row the running skein-engine holds, through
// the built programs: once the running Engine owns the fleet and its
// worker has sent builder's row,
// `skein agent --json` shows it beside builder's state, sourced from the
// Engine; with the Engine stopped, status still answers, the Engine's rows
// one line of what it could not read, and no row shown.
//
// What it costs when this fails: status, the first thing a person runs,
// shows nothing of what the Engine holds, or a stopped Engine takes status
// down with it.
func TestStatusShowsTheRowTheRunningEngineHolds(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1"))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up: exit %d:\n%s", r.Code, r.Out())
	}
	keptByTheEngine(t, dir, env, run)
	client := engineclient.AtSocket(filepath.Join(env[clitest.VarState], "skein"))
	machine := event.LocalMachine()
	for {
		err := client.SeeAgent(ctx, "tidy", machine, "builder-1", time.Now())
		if err == nil {
			break
		}
		if !errors.Is(err, spec.ErrNoAgentState) {
			t.Fatalf("builder-1's sign of life: %v\nthe Engine said:\n%s", err, enginetest.Output(env))
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no row for builder-1 within 2 minutes of up: the Engine said:\n%s", enginetest.Output(env))
		case <-time.After(100 * time.Millisecond):
		}
	}

	status := func(what string) statusEngine {
		t.Helper()
		r := run("fleet", "show", "--json")
		var s statusEngine
		if err := json.Unmarshal([]byte(r.Stdout), &s); r.Code != 0 || err != nil {
			t.Fatalf("%s: status --json: exit %d, %v:\n%s", what, r.Code, err, r.Out())
		}
		return s
	}
	up := status("the Engine running")
	for _, a := range up.Agents {
		if a.Name != "builder-1" {
			continue
		}
		if e := a.Engine; e == nil || e.State != spec.AgentRunning || e.Machine != machine || e.Source != "engine" || e.Seen.IsZero() {
			t.Errorf("builder-1's Engine row in status: %+v, want running on %s, seen, from the Engine", e, machine)
		}
	}
	if u := strings.Join(up.Unread, "\n"); strings.Contains(u, "skein-engine") || strings.Contains(u, "Engine") {
		t.Errorf("status with the Engine running says it is unread: %s", u)
	}

	enginetest.Stop(t, env)
	down := status("the Engine stopped")
	for _, a := range down.Agents {
		if a.Name == "builder-1" && a.Engine != nil {
			t.Errorf("builder-1's Engine row with the Engine stopped: %+v, want none", a.Engine)
		}
	}
	if u := strings.Join(down.Unread, "\n"); !strings.Contains(u, "Engine") && !strings.Contains(u, "skein-engine") {
		t.Errorf("status with the Engine stopped names nothing unread of it: %q", down.Unread)
	}
}
