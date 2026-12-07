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
	"github.com/birdtable/skein/internal/facts/unsent"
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

// ownAcme asks the engine at addr to own the fleet acme, its roster file,
// and gives the answer's status.
func ownAcme(t *testing.T, addr, file string) int {
	t.Helper()
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", addr)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dial}, Timeout: 10 * time.Second}
	body := fmt.Sprintf(`{"contract":%d,"name":%q,"file":%q}`, spec.ContractVersion, "acme", file)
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
		t.Fatalf("own acme: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Logf("own acme: %s", v)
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

	standing := scheduleIn(t, home)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv, said) }()
	if !listens(t, said, done) {
		return
	}
	addr := listeningAt(said.String())
	resolved, err := filepath.EvalSymlinks(home) // the door answers with its folder's real path
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(resolved, "r", "skein", door.Folder, door.Name); addr != want {
		t.Errorf("it listens at %s, not in the run folder's %s", addr, want)
	}
	ownsItsDatabases(t, getenv, addr, home)
	takesInUnsent(t, getenv)
	backsUp(ctx, t, addr)
	standsBy(t, standing, said)
	cancel()
	stopped(t, done, said, addr)
	saidLastUp(t, getenv)
}

// saidLastUp is when the engine was last up, read where a command reads it
// once the engine is down: in the state folder, not beside the socket.
func saidLastUp(t *testing.T, getenv func(string) string) {
	t.Helper()
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if at, err := engineclient.TracesAt(d.State).LastUp(); err != nil || at.IsZero() {
		t.Errorf("when it was last up, in the state folder: %v, %v", at, err)
	}
}

// scheduleIn writes home's machine file a schedule, so the engine backs up as
// it starts, and gives the folder it backs up into.
func scheduleIn(t *testing.T, home string) string {
	t.Helper()
	conf := filepath.Join(home, ".config", "skein")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "machine.toml"), []byte("[backup]\nto = \"~/standing\"\nevery = \"24h\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(home, "standing")
}

// listens waits for the engine to say where it listens. It is false where the
// engine, built without cgo, refused to start as it should.
func listens(t *testing.T, said *syncBuffer, done <-chan int) bool {
	t.Helper()
	limit := time.After(10 * time.Second)
	for !strings.Contains(said.String(), "listening at ") {
		select {
		case <-said.wrote:
		case code := <-done:
			if !hasDatabase {
				if code != 1 || !strings.Contains(said.String(), "built without cgo") {
					t.Errorf("without cgo: %d %q", code, said.String())
				}
				return false
			}
			if strings.Contains(said.String(), door.ErrNotHere.Error()) {
				t.Skip("this system has no Unix socket, and the engine says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
			}
			t.Fatalf("it exited %d before it listened: %q", code, said.String())
		case <-limit:
			t.Fatalf("it did not listen within 10 s: %q", said.String())
		}
	}
	return true
}

// ownsItsDatabases is the machine's database open in the state folder,
// taking an event of the machine, and acme's once the engine at addr owns it.
func ownsItsDatabases(t *testing.T, getenv func(string) string, addr, home string) {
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
	event := spec.SpoolEvent{ID: "m1", TS: time.Now(), Kind: "skein.edge", Src: "edges"}
	if err := engineclient.New(addr, engineclient.Dial{}).PutMachineEvents(t.Context(), []spec.SpoolEvent{event}); err != nil {
		t.Errorf("an event of the machine is not taken: %v", err)
	}
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := ownAcme(t, addr, file); code != http.StatusOK {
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

// takesInUnsent keeps an event of acme's with no row, and waits for the
// engine to write its row, which empties the folder of it.
func takesInUnsent(t *testing.T, getenv func(string) string) {
	t.Helper()
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	event := spec.SpoolEvent{ID: "u1", TS: time.Now(), Project: "acme", Session: "s1", Kind: "turn.start", Src: "claude"}
	if _, err := unsent.Hold(d.State, event); err != nil {
		t.Fatal(err)
	}
	for limit, poll := time.After(10*time.Second), time.Tick(20*time.Millisecond); ; {
		left, err := unsent.Sessions(d.State, "acme")
		if err == nil && len(left) == 0 {
			return
		}
		select {
		case <-poll:
		case <-limit:
			t.Fatalf("the unsent event was not taken in within 10 s: %v, %v", left, err)
		}
	}
}

// backsUp asks the engine at addr, which holds acme, for a backup: one file
// for each database held, in a folder it makes, which it then says it holds.
func backsUp(ctx context.Context, t *testing.T, addr string) {
	t.Helper()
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
}

// standsBy waits for the machine file's scheduled backup in standing.
func standsBy(t *testing.T, standing string, said *syncBuffer) {
	t.Helper()
	for limit, poll := time.After(10*time.Second), time.Tick(20*time.Millisecond); ; {
		if found, err := filepath.Glob(filepath.Join(standing, "machine-*Z.duckdb")); err == nil && len(found) > 0 {
			return
		}
		select {
		case <-poll:
		case <-limit:
			t.Fatalf("no scheduled backup of the machine's database within 10 s: %q", said.String())
		}
	}
}

// stopped is the engine, its context ended, saying so, exiting 0 and leaving
// no socket at addr.
func stopped(t *testing.T, done <-chan int, said *syncBuffer, addr string) {
	t.Helper()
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

// listeningAt is the socket in what an engine said: the rest of its
// "listening at" line alone, as it may say more before this is read.
func listeningAt(said string) string {
	_, after, _ := strings.Cut(said, "listening at ")
	line, _, _ := strings.Cut(after, "\n")
	return strings.TrimSpace(line)
}
