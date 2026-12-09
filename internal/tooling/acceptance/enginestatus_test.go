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

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// statusEngine is what `skein status --json` says of each agent's row in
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
// `skein status --json` shows it beside builder's state, sourced from the
// Engine; with the Engine stopped, status still answers, the Engine's rows
// one line of what it could not read, and no row shown.
//
// What it costs when this fails: status, the first thing a person runs,
// shows nothing of what the Engine holds, or a stopped Engine takes status
// down with it.
func TestStatusShowsTheRowTheRunningEngineHolds(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine's socket is in it, held to a socket path's length
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	engine, client := engineUp(ctx, t, installedEngine(t, nil), dir, env)
	if r := run("up", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: filepath.Join(dir, "skein.toml")}); err != nil { // as up --apply --watch's hand-over has it
		t.Fatalf("own tidy: %v\n%s", err, engine.Out())
	}
	machine := event.LocalMachine()
	for {
		err := client.SeeAgent(ctx, "tidy", machine, "builder", time.Now())
		if err == nil {
			break
		}
		if !errors.Is(err, spec.ErrNoAgentState) {
			t.Fatalf("builder's sign of life: %v\nthe Engine said:\n%s", err, engine.Out())
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no row for builder within 2 minutes of up: the Engine said:\n%s", engine.Out())
		case <-time.After(100 * time.Millisecond):
		}
	}

	status := func(what string) statusEngine {
		t.Helper()
		r := run("status", "--json")
		var s statusEngine
		if err := json.Unmarshal([]byte(r.Stdout), &s); r.Code != 0 || err != nil {
			t.Fatalf("%s: status --json: exit %d, %v:\n%s", what, r.Code, err, r.Out())
		}
		return s
	}
	up := status("the Engine running")
	for _, a := range up.Agents {
		if a.Name != "builder" {
			continue
		}
		if e := a.Engine; e == nil || e.State != spec.AgentRunning || e.Machine != machine || e.Source != "engine" || e.Seen.IsZero() {
			t.Errorf("builder's Engine row in status: %+v, want running on %s, seen, from the Engine", e, machine)
		}
	}
	if u := strings.Join(up.Unread, "\n"); strings.Contains(u, "skein-engine") || strings.Contains(u, "Engine") {
		t.Errorf("status with the Engine running says it is unread: %s", u)
	}

	if r := engine.Stop(); r.Code != 0 {
		t.Fatalf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
	}
	down := status("the Engine stopped")
	for _, a := range down.Agents {
		if a.Name == "builder" && a.Engine != nil {
			t.Errorf("builder's Engine row with the Engine stopped: %+v, want none", a.Engine)
		}
	}
	if u := strings.Join(down.Unread, "\n"); !strings.Contains(u, "Engine") && !strings.Contains(u, "skein-engine") {
		t.Errorf("status with the Engine stopped names nothing unread of it: %q", down.Unread)
	}
}
