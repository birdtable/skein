//go:build cgo

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A row skein-engine holds is what status reads of it: the engine owns
// acme, an agent's row is put through its socket, and status's read of
// the Engine, through the same client skein wires, gives that row, with
// its machine, state and last seen time; a fleet the engine does not own
// is unread, said with why.
//
// What it costs when this fails: status asks the Engine and shows nothing
// of what it holds, so the Engine's record of which agents run is never
// seen.
func TestStatusReadsTheRowsTheEngineHolds(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, func(k string) string { return env[k] }, said) }()
	defer func() { cancel(); <-done }()
	limit := time.After(10 * time.Second)
	for !strings.Contains(said.String(), "listening at ") {
		select {
		case <-said.wrote:
		case code := <-done:
			done <- code
			if strings.Contains(said.String(), door.ErrNotHere.Error()) {
				t.Skip("this system has no Unix socket, and the engine says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
			}
			t.Fatalf("it exited %d before it listened: %q", code, said.String())
		case <-limit:
			t.Fatalf("it did not listen within 10 s: %q", said.String())
		}
	}
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := engineclient.AtSocket(filepath.Join(home, "s", "skein"))
	if _, err := c.Own(t.Context(), spec.Fleet{Name: "acme", File: file}); err != nil {
		t.Fatalf("own acme: %v", err)
	}
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	if err := c.PutAgentState(t.Context(), spec.AgentState{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentRunning,
		Session: "s-1", Launcher: "tmux", Since: at, Seen: at.Add(time.Minute)}); err != nil {
		t.Fatalf("put builder-2's row: %v", err)
	}

	got := statusread.ReadEngine(t.Context(), true, func(ctx context.Context) ([]spec.AgentState, error) { return c.AgentStates(ctx, "acme") })
	row := got.Of("builder-2")
	if got.Unread != "" || row == nil || row.State != spec.AgentRunning || row.Machine != "box" || !row.Since.Equal(at) || !row.Seen.Equal(at.Add(time.Minute)) {
		t.Fatalf("status's read of the Engine: %+v, builder-2 %+v", got, row)
	}
	if got.Of("hub") != nil {
		t.Errorf("a row the engine does not hold: %+v", got)
	}
	other := statusread.ReadEngine(t.Context(), true, func(ctx context.Context) ([]spec.AgentState, error) { return c.AgentStates(ctx, "tidy") })
	if !strings.Contains(other.Unread, "skein-engine did not answer") || !strings.Contains(other.Unread, "not owned") {
		t.Errorf("a fleet the engine does not own: %+v", other)
	}
}
