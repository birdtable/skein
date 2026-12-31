package process_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/go-files/lock"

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
}
