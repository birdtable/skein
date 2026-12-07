//go:build cgo

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// engineUp starts the engine in a home of its own and returns its socket,
// the environment it read and a stop that waits for it to end.
func engineUp(t *testing.T) (string, func(string) string, func() int) {
	t.Helper()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s")}
	getenv := func(k string) string { return env[k] }
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv, said) }()
	for limit := time.After(10 * time.Second); !strings.Contains(said.String(), "listening at "); {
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
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stop := func() int {
		cancel()
		select {
		case code := <-done:
			return code
		case <-time.After(10 * time.Second):
			t.Fatal("it did not stop within 10 s of its context ending")
			return -1
		}
	}
	return strings.TrimSpace(strings.SplitN(said.String(), "listening at ", 2)[1]), getenv, stop
}

// What a Host was given, put through the engine's client, is committed
// into the database of the fleet it names and read back through the
// socket, a kind never given unread; once the engine has stopped, the
// fleet's database holds it.
//
// What it costs when this fails: a Host's copies are taken by the socket
// and kept nowhere, or kept where its guard cannot read them.
func TestTheEngineKeepsWhatAHostWasGivenInItsFleetsDatabase(t *testing.T) {
	t.Parallel()
	addr, getenv, stop := engineUp(t)
	if code := own(t, addr, "tidy", filepath.Join(getenv("HOME"), "skein.toml")); code != http.StatusOK {
		t.Fatalf("own tidy: %d", code)
	}
	c := engineclient.New(addr, engineclient.Dial{})
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	g := spec.Given{
		Config: []spec.GivenConfig{{Agent: "builder-2", Version: "v3", Effective: json.RawMessage(`{"cap":2}`), At: at}},
		Limits: []spec.GivenLimit{{Name: "agents", Amount: 4, At: at}},
	}
	if err := c.PutGiven(t.Context(), "tidy", g); err != nil {
		t.Fatalf("PutGiven: %v", err)
	}
	holds := func(where string, got spec.Given, err error) {
		t.Helper()
		if err != nil || len(got.Config) != 1 || got.Config[0].Version != "v3" || !got.Config[0].At.Equal(at) ||
			len(got.Limits) != 1 || got.Limits[0].Amount != 4 || got.Leases != nil || got.Scopes != nil || got.Approvals != nil {
			t.Errorf("%s holds %+v (%v), want tidy's configuration and limit, every other kind unread", where, got, err)
		}
	}
	got, err := c.LastGiven(t.Context(), "tidy")
	holds("the socket", got, err)
	if _, err := c.LastGiven(t.Context(), "acme"); err == nil || !strings.Contains(err.Error(), "not owned") {
		t.Errorf("acme, not owned: %v, want the engine's refusal", err)
	}
	if code := stop(); code != 0 {
		t.Fatalf("the stop: %d", code)
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenFleetWriter(t.Context(), d, "tidy")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	got, err = db.LastGiven(t.Context(), "tidy")
	holds("tidy's database", got, err)
}
