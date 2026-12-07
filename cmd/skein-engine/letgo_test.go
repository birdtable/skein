//go:build cgo

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// owned reads the fleets the engine at addr says it owns, by name.
func owned(t *testing.T, addr string) []string {
	t.Helper()
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", addr)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dial}, Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://engine"+door.FleetsPath, nil)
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
	var m spec.EngineFleets
	if err := json.Unmarshal(b, &m); err != nil || resp.StatusCode != http.StatusOK || m.Contract != spec.ContractVersion {
		t.Fatalf("the fleets: %d %q %v", resp.StatusCode, b, err)
	}
	names := make([]string, 0, len(m.Fleets))
	for _, f := range m.Fleets {
		names = append(names, f.Name)
	}
	return names
}

// skein-engine lists a fleet once it owns it, and once told to let it go
// lists it no longer and takes no more of its rows: a write for it answers
// 404, and so does a second let-go.
//
// What it costs when this fails: a fleet a person stopped is still the
// engine's, and its worker's word goes on being written.
func TestTheEngineListsAFleetUntilItLetsItGo(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, func(k string) string { return env[k] }, said) }()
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
	if got := owned(t, addr); len(got) != 0 {
		t.Errorf("before it owns any: %v", got)
	}
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}
	if got := owned(t, addr); len(got) != 1 || got[0] != "acme" {
		t.Errorf("once it owns acme: %v", got)
	}

	c := spec.ContractVersion
	letGo := fmt.Sprintf(`{"contract":%d,"name":"acme"}`, c)
	row := fmt.Sprintf(`{"contract":%d,"project":"acme","agent":"builder-2","machine":"box",`+
		`"state":"running","launcher":"tmux","since":"2026-12-07T06:00:00Z","seen":"2026-12-07T06:00:00Z"}`, c)
	if code, body := post(t, addr, door.LetGoPath, letGo); code != http.StatusOK {
		t.Fatalf("let acme go: %d %s", code, body)
	}
	if got := owned(t, addr); len(got) != 0 {
		t.Errorf("once it let acme go: %v", got)
	}
	if code, body := post(t, addr, door.AgentStatePath, row); code != http.StatusNotFound {
		t.Errorf("a row of the fleet let go: %d %s, want 404", code, body)
	}
	if code, body := post(t, addr, door.LetGoPath, letGo); code != http.StatusNotFound {
		t.Errorf("a second let-go: %d %s, want 404", code, body)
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
