//go:build cgo

package main

import (
	"bytes"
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
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// engineUp starts the engine in a home of its own and returns its socket,
// the environment it read and a stop that waits for it to end.
func engineUp(t *testing.T) (string, func(string) string, func() int) {
	t.Helper()
	return engineAt(t, testkit.ShortDir(t))
}

// engineAt is engineUp in home, so a second engine takes up what the first
// and its hooks left there.
func engineAt(t *testing.T, home string) (string, func(string) string, func() int) {
	t.Helper()
	env := placed(map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")})
	getenv := func(k string) string { return env[k] }
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv, said, noLoop) }()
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
	return listeningAt(said.String()), getenv, stop
}

// What a Host was given, put through the engine's client, is committed
// into the database of the fleet it names and read back through the
// socket, a kind never given unread. The put is one line on the ledger
// chain of the machine it was given on, which the socket gives back whole,
// and the same copies given again add none. Once the engine has stopped,
// the fleet's database holds what was put.
//
// What it costs when this fails: a Host's copies are taken by the socket
// and kept nowhere, or kept where its guard cannot read them, or change
// with nothing on the chain to say so.
func TestTheEngineKeepsWhatAHostWasGivenInItsFleetsDatabase(t *testing.T) {
	t.Parallel()
	addr, getenv, stop := engineUp(t)
	if code := ownAcme(t, addr, filepath.Join(getenv("HOME"), "skein.toml")); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}
	c := engineclient.New(addr, engineclient.Dial{})
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	g := spec.Given{
		Config: []spec.GivenConfig{{Agent: "builder-2", Version: "v3", Effective: json.RawMessage(`{"cap":2}`), At: at}},
		Limits: []spec.GivenLimit{{Name: "agents", Amount: 4, At: at}},
	}
	if err := c.PutGiven(t.Context(), "acme", "box", g); err != nil {
		t.Fatalf("PutGiven: %v", err)
	}
	holds := func(where string, got spec.Given, err error) {
		t.Helper()
		if err != nil || len(got.Config) != 1 || got.Config[0].Version != "v3" || !got.Config[0].At.Equal(at) ||
			len(got.Limits) != 1 || got.Limits[0].Amount != 4 || got.Leases != nil || got.Scopes != nil || got.Approvals != nil {
			t.Errorf("%s holds %+v (%v), want acme's configuration and limit, every other kind unread", where, got, err)
		}
	}
	got, err := c.LastGiven(t.Context(), "acme")
	holds("the socket", got, err)
	if err := c.PutGiven(t.Context(), "acme", "box", g); err != nil {
		t.Fatalf("the same copies again: %v", err)
	}
	var lines bytes.Buffer
	if err := c.Ledger(t.Context(), "acme", "box", &lines); err != nil {
		t.Fatalf("acme's ledger: %v", err)
	}
	text := lines.String()
	if rep, err := ledger.Verify(&lines); err != nil || rep.First != nil || rep.Lines != 1 ||
		!strings.Contains(text, `"action":"given"`) || !strings.Contains(text, `"reason":"config 1, limits 1"`) {
		t.Errorf("acme's ledger on box is %+v (%v):\n%s\nwant one whole line of the put that changed it", rep, err, text)
	}
	if _, err := c.LastGiven(t.Context(), "tidy"); err == nil || !strings.Contains(err.Error(), "not owned") {
		t.Errorf("tidy, not owned: %v, want the engine's refusal", err)
	}
	if code := stop(); code != 0 {
		t.Fatalf("the stop: %d", code)
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	got, err = db.LastGiven(t.Context(), "acme")
	holds("acme's database", got, err)
}
