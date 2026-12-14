package process

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-socket/dial"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ask sends body to the engine at the socket addr, on path, a GET where
// body is "", and reads its answer into v: the status.
func ask(t *testing.T, addr, path, body string, v any) int {
	t.Helper()
	dialAt := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, addr)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dialAt}, Timeout: 10 * time.Second}
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(t.Context(), method, "http://engine"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return resp.StatusCode
}

// Run opens the door, says where it listens, owns a fleet it is asked to
// over the socket and reads it back, and returns nil once its context
// ends, the socket gone; a folder it may not listen in is its refusal,
// before it says it listens.
//
// What it costs when this fails: the engine reports a start it never
// made, or a stop leaves its socket behind for the next start to trip on.
func TestRunListensThenStopsCleanly(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	heard := make(chan string, 1)
	done := make(chan error, 1)
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	at := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	go func() {
		done <- Run(ctx, Config{Folder: folder, Listening: func(addr string) { heard <- addr }, Now: func() time.Time { return at }})
	}()

	var addr string
	select {
	case addr = <-heard:
	case err := <-done:
		if errors.Is(err, door.ErrNotHere) {
			t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
		}
		t.Fatalf("Run returned before it listened: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not listen within 10 s")
	}
	if _, err := os.Lstat(addr); err != nil {
		t.Fatalf("no socket at %s: %v", addr, err)
	}
	file := filepath.Join(folder, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var owned spec.EngineFleets
	c := spec.DoorVersion
	if code := ask(t, addr, door.OwnPath, fmt.Sprintf(`{"contract":%d,"name":"acme","file":%q}`, c, file), &owned); code != http.StatusOK ||
		len(owned.Fleets) != 1 || !reflect.DeepEqual(owned.Fleets[0], spec.EngineFleet{Name: "acme", File: file, Since: at}) {
		t.Errorf("own acme: %d %+v", code, owned)
	}
	var read spec.EngineFleets
	if code := ask(t, addr, door.FleetsPath, "", &read); code != http.StatusOK || read.Contract != c || len(read.Fleets) != 1 {
		t.Errorf("what it owns: %d %+v", code, read)
	}
	var refused spec.EngineRefusal
	if code := ask(t, addr, door.LetGoPath, fmt.Sprintf(`{"contract":%d,"name":"tidy"}`, c), &refused); code != http.StatusNotFound || !strings.Contains(refused.Error, "not owned") {
		t.Errorf("let tidy go: %d %+v", code, refused)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the stop: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop within 10 s of its context ending")
	}
	if _, err := os.Lstat(addr); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket is still there: %v", err)
	}

	told := false
	if err := Run(t.Context(), Config{Folder: "relative", Listening: func(string) { told = true }}); err == nil || told {
		t.Errorf("a relative folder: %v, told it listens: %v", err, told)
	}
}
