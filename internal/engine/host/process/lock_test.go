package process

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A second engine with the same lock is refused with ErrRunning, naming
// the process that holds it, before it opens a database or listens, and
// the first goes on answering; once the first stops, the lock is free for
// the next.
//
// What it costs when this fails: two engines of one user each own fleets
// and write the same databases, or a stopped engine keeps every later one
// from starting.
func TestASecondEngineIsRefusedWhileTheFirstRuns(t *testing.T) {
	t.Parallel()
	dir := testkit.ShortDir(t)
	held := filepath.Join(dir, "state", LockName)
	c := Config{Lock: held, Folder: filepath.Join(dir, "state", door.Folder)}
	first, addr, stop := running(t, c)
	defer stop()

	o := &opened{}
	told := false
	second := c
	second.Databases, second.Listening = o, func(string) { told = true }
	err := Run(t.Context(), second)
	if !errors.Is(err, ErrRunning) || !strings.Contains(err.Error(), "process "+strconv.Itoa(os.Getpid())+" has held "+held+" since ") {
		t.Errorf("a second engine: %v, want ErrRunning naming this process and the lock", err)
	}
	if told || len(o.said()) > 0 {
		t.Errorf("the refused engine said it listens (%v) or opened %v", told, o.said())
	}
	var up spec.EngineUp
	if code := ask(t, addr, door.UpPath, "", &up); code != http.StatusOK || up.Contract != spec.ContractVersion {
		t.Errorf("the first, after the second was refused: %d %+v", code, up)
	}

	stop()
	if err := <-first; err != nil {
		t.Fatalf("the first's stop: %v", err)
	}
	next, _, stopNext := running(t, c)
	stopNext()
	if err := <-next; err != nil {
		t.Errorf("the next engine, after the first stopped: %v", err)
	}
}

// running starts an engine with c and waits until it listens: what Run
// returns, its socket's path, and the stop, which may be called twice.
func running(t *testing.T, c Config) (done <-chan error, addr string, stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	heard := make(chan string, 1)
	ended := make(chan error, 1)
	c.Listening = func(a string) { heard <- a }
	go func() { ended <- Run(ctx, c) }()
	select {
	case addr = <-heard:
	case err := <-ended:
		cancel()
		if errors.Is(err, door.ErrNotHere) {
			t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
		}
		t.Fatalf("Run returned before it listened: %v", err)
	case <-time.After(time.Minute):
		cancel()
		t.Fatal("Run did not listen within a minute")
	}
	return ended, addr, cancel
}
