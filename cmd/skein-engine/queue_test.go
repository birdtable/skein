//go:build cgo

package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet's queue and its round's timer, sent through the engine's client
// as a round sends them, are committed into the database of the fleet they
// name: a start put twice while it waits is one row at the fleet's first
// seq, a start put done ends it, and the timer reads back as set, once the
// engine has stopped.
//
// What it costs when this fails: the Orchestrator's queue and timers never
// reach a fleet's database, or a round's every send adds a row.
func TestTheEngineKeepsAFleetsQueueAndTimersInItsDatabase(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")}
	getenv := func(k string) string { return env[k] }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv, said) }()
	if !listens(t, said, done) {
		return
	}
	addr := strings.TrimSpace(strings.SplitN(said.String(), "listening at ", 2)[1])
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}
	c := engineclient.New(addr, engineclient.Dial{})
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	start := func(agent, state string) spec.Queued {
		return spec.Queued{Project: "acme", Action: spec.QueueStart, Agent: agent, Machine: "box", State: state, CreatedAt: at}
	}
	for _, q := range []spec.Queued{start("builder-2", spec.QueueWaiting), start("builder-2", spec.QueueWaiting),
		start("hub", spec.QueueWaiting), start("hub", spec.QueueDone)} {
		if err := c.PutQueued(t.Context(), q); err != nil {
			t.Fatalf("PutQueued %+v: %v", q, err)
		}
	}
	tm := spec.Timer{Project: "acme", Name: "round", Every: time.Minute, FiresAt: at.Add(time.Minute), Action: "round", LastFiredAt: at}
	if err := c.PutTimer(t.Context(), tm); err != nil {
		t.Fatalf("PutTimer: %v", err)
	}
	if got, err := c.Queued(t.Context(), "acme"); err != nil || len(got) != 1 || got[0].Agent != "builder-2" || got[0].Seq != 1 {
		t.Errorf("acme's open rows through the socket: %+v (%v), want builder-2's start at seq 1", got, err)
	}
	cancel()
	stopped(t, done, said, addr)

	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if got, err := db.Queued(t.Context(), "acme"); err != nil || len(got) != 1 || got[0].Agent != "builder-2" || got[0].Seq != 1 {
		t.Errorf("acme's database holds the open rows %+v (%v), want builder-2's start at seq 1", got, err)
	}
	if got, err := db.Timers(t.Context(), "acme"); err != nil || len(got) != 1 || got[0].Every != time.Minute || !got[0].FiresAt.Equal(tm.FiresAt) {
		t.Errorf("acme's database holds the timers %+v (%v), want the round's", got, err)
	}
}
