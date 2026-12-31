package process_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Every answer says since when the Engine is not connected, and how many
// events wait; it is connected from its first write until its connection
// closes.
//
// What it costs when this fails: a screen shows rows the Engine stopped
// writing as if they were now.
func TestEveryAnswerSaysWhetherTheEngineIsConnected(t *testing.T) {
	t.Parallel()
	p := serve(t, process.Config{Databases: &written{}, Waiting: func() (int, error) { return 3, nil }, Machine: "box",
		Installed: func(context.Context, int) (bool, error) { return true, nil }})
	path := filepath.Join(p.config.State, spec.EngineLockName)
	l, err := lock.Wait(t.Context(), path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() })
	if err := l.Note("the test's"); err != nil {
		t.Fatal(err)
	}
	engine := databaseclient.At(p.config.State)
	other := databaseclient.At(p.config.State)
	t.Cleanup(other.Close)
	asked := func() spec.DatabaseStanding {
		t.Helper()
		a, err := other.To("fleet-acme")(t.Context(), spec.DatabaseMessage{Name: "nothing"})
		if err != nil {
			t.Fatal(err)
		}
		if a.Standing.EventsWaiting != 3 || a.Standing.EventsUnread {
			t.Errorf("events wait: %+v, want 3", a.Standing)
		}
		return a.Standing
	}

	before := asked().EngineAwaySince
	if before.IsZero() {
		t.Error("with no Engine yet, an answer says it is connected")
	}
	if h, err := other.Health(t.Context()); err != nil || h.EngineAwaySince == nil || !h.EngineAwaySince.Equal(before) {
		t.Errorf("the health says %+v, %v, want away since %v", h, err, before)
	}
	if err := databaseclient.New(engine.To("fleet-acme"), "a run").DropStart(t.Context(), "acme", "box", "hub"); err != nil {
		t.Fatal(err)
	}
	if got := asked().EngineAwaySince; !got.IsZero() {
		t.Errorf("after the Engine wrote, an answer says away since %v", got)
	}
	engine.Close()
	// The server sees the close a moment after the client made it.
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for end := time.After(hang); ; {
		got := asked().EngineAwaySince
		if got.After(before) {
			return
		}
		select {
		case <-tick.C:
		case <-end:
			t.Fatalf("after the Engine's connection closed, away since %v, want after %v", got, before)
		}
	}
}
