//go:build cgo

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-socket/dial"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet the engine does not own has its ledger: a line recorded over the
// socket is read back, and the fleet is on no list. A read of a fleet with
// no database answers no line, whole, and makes none.
//
// What it costs when this fails: a command run for a fleet no watch holds
// loses its line, or reading a ledger leaves a database behind.
func TestAnUnownedFleetRecordsAndReadsItsLedger(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := placed(map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")})
	getenv := func(k string) string { return env[k] }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv, said, noLoop) }()
	limit := time.After(10 * time.Second)
	for !strings.Contains(said.String(), "listening at ") {
		select {
		case <-said.wrote:
		case code := <-done:
			t.Fatalf("it exited %d before it listened: %q", code, said.String())
		case <-limit:
			t.Fatalf("it did not listen within 10 s: %q", said.String())
		}
	}
	_, after, _ := strings.Cut(said.String(), "listening at ")
	addr, _, _ := strings.Cut(after, "\n") // a later line may be there already

	line := fmt.Sprintf(`{"contract":%d,"project":"acme","line":{"project":"acme","machine":"box","action":"sent","at":"2026-01-02T03:04:05Z","reason":"one"}}`, spec.DoorVersion)
	if code, body := post(t, addr, door.LedgerPath, line); code != http.StatusOK {
		t.Fatalf("record: %d %s", code, body)
	}
	if code, body := get(t, addr, door.LedgerPath+"?fleet=acme"); code != http.StatusOK || !strings.Contains(body, `"one"`) {
		t.Errorf("acme's ledger: %d %q, want the line recorded", code, body)
	}
	if code, body := get(t, addr, door.LedgerPath+"?fleet=tidy"); code != http.StatusOK || body != "" {
		t.Errorf("tidy's ledger: %d %q, want no line", code, body)
	}
	if code, body := get(t, addr, door.FleetsPath); code != http.StatusOK || strings.Contains(body, "acme") {
		t.Errorf("the fleets owned: %d %q, want acme not among them", code, body)
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.FleetDatabase("tidy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(p)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the read of tidy's ledger left %s: %v", filepath.Dir(p), err)
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("the stop: %d %q", code, said.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it did not stop within 10 s of its context ending")
	}
}

// get asks path of the engine at addr, and gives the answer's status and body.
func get(t *testing.T, addr, path string) (int, string) {
	t.Helper()
	dialAt := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, addr)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dialAt}, Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://engine"+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}
