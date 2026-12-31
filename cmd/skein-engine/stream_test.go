//go:build cgo

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// moved is the next commit on the stream, or fails t after a while. The line
// skein-database keeps of whom it lets write is passed over, as it is of the
// first write, whichever that is, and so is the machine's database read again,
// as the Engine first hears skein-database's stream.
func moved(t *testing.T, s <-chan spec.Moved) spec.Moved {
	t.Helper()
	late := time.After(30 * time.Second)
	for {
		select {
		case m, ok := <-s:
			if !ok {
				t.Fatal("the stream ended")
			}
			if m.What == spec.LedgerWriteGranted || m.Project == "" && m.Table == "" {
				continue
			}
			return m
		case <-late:
			t.Fatal("no commit came on the stream")
		}
	}
}

// movedRow is the next commit of a row: a fleet owned before the Engine first
// hears skein-database's stream is read again as it does.
func movedRow(t *testing.T, s <-chan spec.Moved) spec.Moved {
	t.Helper()
	for {
		if m := moved(t, s); m.Table != "" {
			return m
		}
	}
}

// The program as it is built streams its commits through the socket: a
// row of acme's put says agent_state moved; a reader handed its cursor back
// is told only what came after it; the stop ends every stream at once and
// does not wait on it; and after a restart, a cursor from the run before
// is told to read acme again.
//
// What it costs when this fails: a reader of the socket never hears a row
// move, hears it twice, keeps the engine from stopping, or goes on from a
// cursor the new run never counted and misses what changed meanwhile.
func TestTheEngineStreamsItsCommitsThroughTheSocket(t *testing.T) {
	t.Parallel()
	b, home := builtForRounds(t)
	p, addr := listening(t, b)
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := engineclient.New(addr, engineclient.Dial{})
	if _, err := c.Own(t.Context(), spec.Fleet{Name: "acme", File: file}); err != nil {
		t.Fatalf("own acme: %v", err)
	}
	now, err := c.Follow(t.Context(), spec.StreamCursor{})
	if err != nil {
		t.Fatalf("follow from now: %v", err)
	}
	at := time.Now().UTC()
	if err := c.PutAgentState(t.Context(), spec.AgentState{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentRunning,
		Launcher: "tmux", Since: at, Seen: at}); err != nil {
		t.Fatal(err)
	}
	first := movedRow(t, now)
	if first.Project != "acme" || first.Table != "agent_state" || first.Cursor.Run == "" {
		t.Fatalf("a row put: %+v", first)
	}
	if err := c.SeeAgent(t.Context(), "acme", "box", "builder-2", at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	second := movedRow(t, now)
	resumed, err := c.Follow(t.Context(), first.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	if got := movedRow(t, resumed); got != second {
		t.Errorf("resumed after %+v: %+v, want only %+v", first.Cursor, got, second)
	}

	if err := p.Interrupt(); err != nil {
		t.Fatal(err)
	}
	r, stopped := p.Wait, make(chan struct{})
	var code int
	var out string
	go func() { defer close(stopped); w := r(); code, out = w.Code, w.Out() }()
	select {
	case <-stopped:
	case <-time.After(4 * time.Second):
		t.Errorf("the stop took more than 4s with two streams open: it waited on them")
		<-stopped
	}
	if code != 0 {
		t.Fatalf("the stop: %d\n%s", code, out)
	}
	for _, s := range []<-chan spec.Moved{now, resumed} {
		select {
		case m, ok := <-s:
			if ok {
				t.Errorf("a stream goes on after the stop: %+v", m)
			}
		case <-time.After(10 * time.Second):
			t.Error("a stream was not ended by the stop")
		}
	}

	// The restarted Engine writes into home until it ends: stop it and wait
	// before the folder's removal runs.
	restarted, addr := listening(t, b)
	t.Cleanup(func() { _ = restarted.Interrupt(); restarted.Wait() })
	again, err := engineclient.New(addr, engineclient.Dial{}).Follow(t.Context(), second.Cursor)
	if err != nil {
		t.Fatalf("follow after the restart: %v", err)
	}
	if got := moved(t, again); got.Project != "acme" || got.Table != "" || got.Cursor.Run == second.Cursor.Run {
		t.Errorf("a cursor of the run before: %+v, want acme read again in the new run", got)
	}
}
