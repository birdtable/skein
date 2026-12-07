//go:build cgo

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A message handed to the program as it is built reaches the session of
// the agent it is for: the engine owns acme, builder-2 runs on this machine,
// and a message for it goes into its inbox, where its session's hook takes
// it, delivered into its session, its row written before the answer; once
// the engine has stopped, the fleet's database holds the delivery retry set
// for it. A message for an agent never started here is held, in its inbox for
// its first start, and one for an agent another machine runs is held in the
// fleet's outbox until the link is back.
//
// What it costs when this fails: a message between two agents of one
// machine has no way through the Engine, or goes through it and never
// reaches the session; a message for another machine's agent is refused
// rather than kept for the link.
func TestAMessageHandedToTheEngineReachesTheSession(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	p, addr := listening(t, b)
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := engineclient.New(addr, engineclient.Dial{})
	if _, err := c.Own(t.Context(), "acme", file); err != nil {
		t.Fatalf("own acme: %v", err)
	}
	machine, now := spool.LocalMachine(), time.Now().UTC()
	if err := c.PutAgentState(t.Context(), spec.AgentState{Project: "acme", Agent: "builder-2", Machine: machine, State: spec.AgentRunning,
		Session: "s-1", Launcher: "tmux", Since: now, Seen: now}); err != nil {
		t.Fatalf("builder-2's row: %v", err)
	}
	if err := c.PutAgentState(t.Context(), spec.AgentState{Project: "acme", Agent: "lead", Machine: "box", State: spec.AgentRunning,
		Session: "s-9", Launcher: "tmux", Since: now, Seen: now}); err != nil {
		t.Fatalf("lead's row, on box: %v", err)
	}

	got, err := c.Send(t.Context(), spec.HostMessage{ID: "m1", Project: "acme", From: "hub", To: "builder-2", Text: "take the next ticket", At: now})
	if err != nil || got.Delivered.IsZero() || got.Session != "s-1" || got.Held != "" {
		t.Fatalf("a message for builder-2, running here: %+v, %v", got, err)
	}
	held, err := c.Send(t.Context(), spec.HostMessage{ID: "m2", Project: "acme", From: "hub", To: "newbie", Text: "welcome", At: now})
	if err != nil || !held.Delivered.IsZero() || !strings.Contains(held.Held, "its first start delivers it") {
		t.Errorf("a message for an agent never started here: %+v, %v", held, err)
	}
	away, err := c.Send(t.Context(), spec.HostMessage{ID: "m4", Project: "acme", From: "hub", To: "lead", Text: "rebase onto main", At: now})
	if err != nil || !away.Delivered.IsZero() || !strings.Contains(away.Held, "held in the outbox") {
		t.Errorf("a message for an agent box runs: %+v, %v", away, err)
	}
	if _, err := c.Send(t.Context(), spec.HostMessage{ID: "m3", Project: "tidy", From: "hub", To: "lead", Text: "x", At: now}); err == nil ||
		!strings.Contains(err.Error(), "not owned") {
		t.Errorf("a message for a fleet the engine does not own: %v", err)
	}

	d, err := dirs.ReadHere(func(k string) string {
		return map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_CONFIG_HOME": filepath.Join(home, "c"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	for agent, text := range map[string]string{"builder-2": "take the next ticket", "newbie": "welcome"} {
		notes, _, err := inbox.Held(d, "acme", agent)
		if err != nil || len(notes) != 1 || notes[0].Text != text || notes[0].From != "hub" {
			t.Errorf("%s's inbox: %+v, %v", agent, notes, err)
		}
	}

	if err := p.Interrupt(); err != nil {
		t.Fatal(err)
	}
	if r := p.Wait(); r.Code != 0 {
		t.Fatalf("the stop: %d\n%s", r.Code, r.Out())
	}
	keptForAcme(t, d, machine)
}

// keptForAcme holds acme's database, once the engine has stopped, to what
// the messages left: the delivery retry set for m1, and m4 in the outbox
// for box.
func keptForAcme(t *testing.T, d paths.Dirs, machine string) {
	t.Helper()
	db, err := store.OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	timers, err := db.HostTimers(t.Context(), "acme", machine)
	if err != nil || len(timers) != 1 || timers[0].Kind != spec.TimerDeliverRetry || timers[0].Ref != "m1" {
		t.Errorf("the delivery's retry: %+v, %v", timers, err)
	}
	kept, err := db.HeldMessages(t.Context(), "acme")
	if err != nil || len(kept) != 1 || kept[0].ToMachine != "box" || kept[0].ID != "m4" || kept[0].Text != "rebase onto main" {
		t.Errorf("acme's outbox: %+v, %v", kept, err)
	}
}
