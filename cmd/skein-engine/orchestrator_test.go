//go:build cgo

package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The place that orchestrates a fleet, sent over the engine's socket, is
// committed into the database of the fleet it names, where it is read once
// the engine has stopped, as sent. A fleet the engine does not own answers
// 404 and a place the record does not know 400, and neither is written: the
// fleet not owned has no orchestrator recorded, and acme's row is the one
// sent.
//
// What it costs when this fails: the engine records an Orchestrator into a
// fleet it does not own, or a row the record refuses half way.
func TestTheEngineRecordsAFleetsOrchestratorInItsDatabase(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")}
	getenv := func(k string) string { return env[k] }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv, said) }()
	limit := time.After(10 * time.Second)
	for !strings.Contains(said.String(), "listening at ") {
		select {
		case <-said.wrote:
		case code := <-done:
			if strings.Contains(said.String(), door.ErrNotHere.Error()) {
				t.Skip("this system has no Unix socket, and the engine says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
			}
			t.Fatalf("it exited %d before it listened: %q", code, said.String())
		case <-limit:
			t.Fatalf("it did not listen within 10 s: %q", said.String())
		}
	}
	addr := strings.TrimSpace(strings.SplitN(said.String(), "listening at ", 2)[1])
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := own(t, addr, "acme", file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}

	c := spec.ContractVersion
	for _, w := range []struct {
		what, body string
		status     int
	}{
		{"acme's orchestrator", fmt.Sprintf(`{"contract":%d,"project":"acme","place":"machine","machine":"box","since":"2026-12-07T06:00:00Z","protocol":1}`, c), http.StatusOK},
		{"tidy's, not owned", fmt.Sprintf(`{"contract":%d,"project":"tidy","place":"machine","machine":"box","since":"2026-12-07T06:00:00Z","protocol":1}`, c), http.StatusNotFound},
		{"acme's, in no place the record knows", fmt.Sprintf(`{"contract":%d,"project":"acme","place":"cloud","since":"2026-12-07T07:00:00Z","protocol":1}`, c), http.StatusBadRequest},
	} {
		if code, body := post(t, addr, door.OrchestratorPath, w.body); code != w.status {
			t.Errorf("%s: %d %s, want %d", w.what, code, body, w.status)
		}
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("the stop: %d %q", code, said.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it did not stop within 10 s of its context ending")
	}

	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := d.FleetDatabase("tidy"); err != nil {
		t.Fatal(err)
	} else if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("tidy, not owned, has a database at %s (%v)", p, err)
	}
	db, err := store.OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	want := spec.Orchestrator{Project: "acme", Place: spec.PlaceMachine, Machine: "box",
		Since: time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC), Protocol: 1}
	if got, ok, err := db.Orchestrator(t.Context(), "acme"); err != nil || !ok || got != want {
		t.Errorf("acme's orchestrator is %+v (%v, %v), want %+v", got, ok, err, want)
	}
}
