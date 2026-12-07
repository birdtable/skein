package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// syncBuffer is a buffer the program writes to while the test reads it;
// wrote is signalled after each write.
type syncBuffer struct {
	mu    sync.Mutex
	b     bytes.Buffer
	wrote chan struct{}
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.b.Write(p)
	select {
	case s.wrote <- struct{}{}:
	default:
	}
	return n, err
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// own asks the engine at addr to own the fleet name, its roster file, and
// gives the answer's status.
func own(t *testing.T, addr, name, file string) int {
	t.Helper()
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", addr)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dial}, Timeout: 10 * time.Second}
	body := fmt.Sprintf(`{"contract":%d,"name":%q,"file":%q}`, spec.ContractVersion, name, file)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://engine"+door.OwnPath, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var v json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatalf("own %s: %v", name, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Logf("own %s: %s", name, v)
	}
	return resp.StatusCode
}

// skein-engine opens the machine's database in skein's state folder,
// listens in the engine folder of skein's sockets folder, the run folder,
// even where the state folder is too deep for a socket's path, says where,
// opens a fleet's database in the state folder as it owns the fleet, and
// on a stop says so and exits 0, the socket gone; an argument is refused
// with 2, and nothing listens. Built without cgo it has no database, and
// refuses to start with 1, saying why.
//
// What it costs when this fails: the engine listens somewhere skein does
// not look, never listens where the state folder is deep, keeps its
// databases somewhere skein does not, or a stop leaves a socket behind.
func TestTheEngineListensInItsSocketsFolderAndStops(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	deep := filepath.Join(home, strings.Repeat("a-folder-deep-under-the-home/", 4))
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": deep, "XDG_RUNTIME_DIR": filepath.Join(home, "r")}
	if n := len(filepath.Join(deep, "skein", door.Folder, door.Name)); n <= 108 {
		t.Fatalf("the state folder is %d bytes with the socket's name, short enough for a socket's path", n)
	}
	getenv := func(k string) string { return env[k] }

	var refused bytes.Buffer
	if code := run(t.Context(), []string{"up"}, getenv, &refused); code != 2 || !strings.Contains(refused.String(), "takes no arguments") {
		t.Errorf("an argument: %d %q", code, refused.String())
	}

	// A schedule in the machine file, so the engine backs up as it starts.
	standing := filepath.Join(home, "standing")
	conf := filepath.Join(home, ".config", "skein")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "machine.toml"), []byte("[backup]\nto = \"~/standing\"\nevery = \"24h\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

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
			if !hasDatabase {
				if code != 1 || !strings.Contains(said.String(), "built without cgo") {
					t.Errorf("without cgo: %d %q", code, said.String())
				}
				return
			}
			if strings.Contains(said.String(), door.ErrNotHere.Error()) {
				t.Skip("this system has no Unix socket, and the engine says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
			}
			t.Fatalf("it exited %d before it listened: %q", code, said.String())
		case <-limit:
			t.Fatalf("it did not listen within 10 s: %q", said.String())
		}
	}
	addr := strings.TrimSpace(strings.SplitN(said.String(), "listening at ", 2)[1])
	resolved, err := filepath.EvalSymlinks(home) // the door answers with its folder's real path
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(resolved, "r", "skein", door.Folder, door.Name); addr != want {
		t.Errorf("it listens at %s, not in the run folder's %s", addr, want)
	}
	databasesOpen(t, getenv, home, addr)
	backedUp(ctx, t, addr, standing, said)
	cancel()
	select {
	case code := <-done:
		if code != 0 || !strings.HasSuffix(said.String(), "stopped\n") {
			t.Errorf("the stop: %d %q", code, said.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it did not stop within 10 s of its context ending")
	}
	if _, err := os.Lstat(addr); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket is still there: %v", err)
	}
}

// databasesOpen holds that the engine at addr, run with getenv, has the
// machine's database open in the state folder, and a fleet's there once it
// owns it.
func databasesOpen(t *testing.T, getenv func(string) string, home, addr string) {
	t.Helper()
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	machine, err := d.MachineDatabase()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(machine); err != nil {
		t.Errorf("the machine's database is not open in the state folder: %v", err)
	}
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := own(t, addr, "acme", file); code != http.StatusOK {
		t.Errorf("own acme: %d", code)
	}
	fleet, err := d.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fleet); err != nil {
		t.Errorf("acme's database is not open in the state folder: %v", err)
	}
}

// backedUp holds that a backup asked of the engine at addr is one file for
// each database held, that the socket says the folder holds those, and that
// the machine file's schedule backs up into standing as the engine starts.
func backedUp(ctx context.Context, t *testing.T, addr, standing string, said *syncBuffer) {
	t.Helper()
	// A backup asked of the socket is one file for each database held.
	into := filepath.Join(isolate.TempDir(t), "backups") // not there yet
	made, err := engineclient.New(addr, engineclient.Dial{}).Backup(ctx, into, 2)
	if err != nil || len(made) != 2 || made[0].Database != "machine" || made[1].Database != "fleet-acme" {
		t.Fatalf("a backup: %+v, %v", made, err)
	}
	for _, b := range made {
		if fi, err := os.Stat(b.Path); b.Error != "" || err != nil || fi.Size() == 0 || filepath.Dir(b.Path) != into {
			t.Errorf("%s: %+v, %v", b.Database, b, err)
		}
	}
	// And the socket says the folder holds those.
	last, err := engineclient.New(addr, engineclient.Dial{}).Last(ctx, into)
	if err != nil || len(last) != len(made) {
		t.Fatalf("the newest backups: %+v, %v", last, err)
	}
	for i, b := range last {
		if b.Path != made[i].Path || b.Taken.IsZero() || b.Error != "" {
			t.Errorf("%s: newest %+v, made %+v", b.Database, b, made[i])
		}
	}
	for limit, poll := time.After(10*time.Second), time.Tick(20*time.Millisecond); ; {
		if found, err := filepath.Glob(filepath.Join(standing, "machine-*Z.duckdb")); err == nil && len(found) > 0 {
			break
		}
		select {
		case <-poll:
		case <-limit:
			t.Fatalf("no scheduled backup of the machine's database within 10 s: %q", said.String())
		}
	}
}
