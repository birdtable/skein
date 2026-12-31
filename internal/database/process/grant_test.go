package process_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-socket/dial"
	"github.com/birdtable/go-socket/peer"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// written is a database of a test: the writes it stored and the lines of its
// ledger.
type written struct {
	mu            sync.Mutex
	drops, grants []string
}

func (w *written) Open(context.Context, string) (io.Closer, error) { return w, nil }

func (w *written) Close() error { return nil }

func (w *written) DropStart(_ context.Context, _, _, agent string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.drops = append(w.drops, agent)
	return nil
}

func (w *written) RecordLine(_ context.Context, project string, line []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.grants = append(w.grants, project+" "+string(line))
	return nil
}

func (w *written) seen() (drops, grants []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.drops, w.grants
}

// Only the process that holds the Engine's lock and runs the installed
// skein-engine writes, and it has one line in the ledger for it.
//
// What it costs when this fails: a program an agent runs changes skein's
// rows, or the Engine's writes leave no trace of who was let in.
func TestOnlyTheEngineWrites(t *testing.T) {
	t.Parallel()
	db := &written{}
	var installed sync.Map
	said := make(chan string, 4)
	p := serve(t, process.Config{Databases: db, Waiting: func() (int, error) { return 0, nil }, Machine: "box",
		Installed: func(_ context.Context, pid int) (bool, error) {
			_, ok := installed.Load(pid)
			return ok, nil
		}, Say: func(format string, a ...any) { said <- fmt.Sprintf(format, a...) }})
	client := databaseclient.New(p.To("fleet-acme"), "a run")
	write := func() error { return client.DropStart(t.Context(), "acme", "box", "hub") }
	refused := func(why string) {
		t.Helper()
		if err := write(); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("a write came to %v, want it refused: %s", err, why)
		}
		if drops, grants := db.seen(); len(drops) != 0 || len(grants) != 0 {
			t.Errorf("a refused write left writes %v and lines %v", drops, grants)
		}
	}

	refused("no skein-engine holds its lock")

	path := filepath.Join(p.config.State, spec.EngineLockName)
	l, err := lock.Wait(t.Context(), path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() })
	if err := l.Note("the test's"); err != nil {
		t.Fatal(err)
	}
	refused("is not the installed skein-engine")

	installed.Store(os.Getpid(), true)
	for range 2 {
		if err := write(); err != nil {
			t.Fatal(err)
		}
	}
	drops, grants := db.seen()
	if len(drops) != 2 || len(grants) != 1 || !strings.HasPrefix(grants[0], "acme ") || !strings.Contains(grants[0], `"action":"write granted"`) {
		t.Errorf("two writes left writes %v and lines %v, want both stored and one line", drops, grants)
	}

	// The machine's database has no ledger.
	machine := databaseclient.New(p.To("machine"), "a run")
	for range 2 {
		if err := machine.DropStart(t.Context(), "acme", "box", "hub"); err != nil {
			t.Fatal(err)
		}
	}
	if drops, grants := db.seen(); len(drops) != 4 || len(grants) != 1 {
		t.Errorf("two writes to the machine's left writes %v and lines %v, want both stored and no line", drops, grants)
	}
	if len(said) != 1 {
		t.Fatalf("the log has %d lines for the machine's grant, want one", len(said))
	}
	if line := <-said; !strings.HasPrefix(line, "machine: skein-engine, process ") {
		t.Errorf("the log says %q of the machine's grant", line)
	}

	// Where the system names the process, a message that says another one is
	// still its sender's.
	if !peer.NamesProcess() {
		return
	}
	if answer := sayingAnother(t, p.config.State); strings.Contains(answer, "may not write") {
		t.Errorf("a write that says it is process 1 was answered %s, want its sender let in", answer)
	}
}

// sayingAnother sends a write that names process 1 as its sender, on a
// connection of its own to the skein-database of state, and is its answer.
func sayingAnother(t *testing.T, state string) string {
	t.Helper()
	addr, err := os.ReadFile(filepath.Join(state, spec.DatabaseSocketFolder, spec.DatabaseSocketRecord))
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, strings.TrimSpace(string(addr)))
	}}}
	defer c.CloseIdleConnections()
	body := `{"name":"` + spec.DatabaseWrites()[0] + `","run":"another run","number":1}`
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+spec.DatabaseProgram+spec.DatabaseWritePath+"fleet-acme", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set(spec.DatabaseWriterHeader, "1")
	resp, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	if err := errors.Join(err, resp.Body.Close()); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// a maker is a home of databases where fleet-acme's is not made yet.
type maker struct {
	*written
	made atomic.Bool
}

func (m *maker) Open(_ context.Context, name string) (io.Closer, error) {
	if name != "machine" && !m.made.Load() {
		return nil, process.ErrNoDatabase
	}
	return m.written, nil
}

func (m *maker) Make(context.Context, string) (io.Closer, error) {
	m.made.Store(true)
	return m.written, nil
}

// A fleet's database is made on the Engine's order alone: anyone else's makes
// nothing, and an open never does.
//
// What it costs when this fails: a mistyped fleet leaves a database behind,
// or a new fleet never gets one and every agent of it is refused.
func TestTheEngineAloneMakesAFleetsDatabase(t *testing.T) {
	t.Parallel()
	all := &maker{written: &written{}}
	p := serve(t, process.Config{Databases: all, Waiting: func() (int, error) { return 0, nil }, Machine: "box",
		Installed: func(context.Context, int) (bool, error) { return true, nil }})
	if err := p.Make(t.Context(), "fleet-acme"); err == nil || !strings.Contains(err.Error(), "no skein-engine holds its lock") || all.made.Load() {
		t.Errorf("with no Engine the order came to %v, made %t, want it refused and nothing made", err, all.made.Load())
	}
	path := filepath.Join(p.config.State, spec.EngineLockName)
	l, err := lock.Wait(t.Context(), path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() })
	if err := l.Note("the test's"); err != nil {
		t.Fatal(err)
	}
	if err := p.Open(t.Context(), "fleet-acme"); err == nil || all.made.Load() {
		t.Errorf("the Engine's open came to %v, made %t, want nothing made", err, all.made.Load())
	}
	for range 2 {
		if err := p.Make(t.Context(), "fleet-acme"); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Open(t.Context(), "fleet-acme"); err != nil || !all.made.Load() {
		t.Errorf("once made, the open came to %v", err)
	}
}
