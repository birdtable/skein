//go:build cgo

package main

import (
	"context"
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

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// post sends body to path on the engine at addr, and gives the answer's
// status and body.
func post(t *testing.T, addr, path, body string) (int, string) {
	t.Helper()
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", addr)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dial}, Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://engine"+path, strings.NewReader(body))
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

// An agent's state and its sign of life, sent over the engine's socket,
// are committed into the database of the fleet they name, where they are
// read once the engine has stopped: the row as sent, its last seen time
// moved forward. A sign of life of an agent with no row answers 404, and a
// request of another contract 409, each writing nothing.
//
// What it costs when this fails: the Host's word on an agent never reaches
// the fleet's database, and nothing knows which agents run.
func TestTheEngineCommitsAnAgentsRowsIntoItsFleetsDatabase(t *testing.T) {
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
		what, path, body string
		status           int
	}{
		{"builder-2's state", door.AgentStatePath, fmt.Sprintf(`{"contract":%d,"project":"acme","agent":"builder-2","machine":"box",`+
			`"state":"running","session":"s-1","launcher":"tmux","since":"2026-12-07T06:00:00Z","seen":"2026-12-07T06:00:00Z"}`, c), http.StatusOK},
		{"its sign of life", door.SeenPath, fmt.Sprintf(`{"contract":%d,"project":"acme","machine":"box","agent":"builder-2","at":"2026-12-07T06:05:00Z"}`, c), http.StatusOK},
		{"hub's, with no row", door.SeenPath, fmt.Sprintf(`{"contract":%d,"project":"acme","machine":"box","agent":"hub","at":"2026-12-07T06:05:00Z"}`, c), http.StatusNotFound},
		{"a state of another contract", door.AgentStatePath, fmt.Sprintf(`{"contract":%d,"project":"acme","agent":"hub","machine":"box",`+
			`"state":"running","launcher":"tmux","since":"2026-12-07T06:00:00Z","seen":"2026-12-07T06:00:00Z"}`, c+1), http.StatusConflict},
	} {
		if code, body := post(t, addr, w.path, w.body); code != w.status {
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
	db, err := store.OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	got, err := db.AgentStates(t.Context(), "acme")
	since := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	want := spec.AgentState{Project: "acme", Agent: "builder-2", Machine: "box", State: spec.AgentRunning, Session: "s-1",
		Launcher: "tmux", Since: since, Seen: since.Add(5 * time.Minute)}
	if err != nil || len(got) != 1 || !got[0].Since.Equal(want.Since) || !got[0].Seen.Equal(want.Seen) || !got[0].Wake.IsZero() {
		t.Fatalf("acme's agent states: %+v, %v; want only %+v", got, err, want)
	}
	got[0].Since, got[0].Seen = want.Since, want.Seen
	if got[0] != want {
		t.Errorf("acme's agent state is %+v, want %+v", got[0], want)
	}
}
