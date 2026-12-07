package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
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

// skein-engine listens in the engine folder of skein's state folder, says
// where, and on a stop says so and exits 0, the socket gone; an argument
// is refused with 2, and nothing listens.
//
// What it costs when this fails: the engine listens somewhere skein does
// not look, or a stop leaves a socket behind.
func TestTheEngineListensInTheStateFolderAndStops(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s")}
	getenv := func(k string) string { return env[k] }

	var refused bytes.Buffer
	if code := run(t.Context(), []string{"up"}, getenv, &refused); code != 2 || !strings.Contains(refused.String(), "takes no arguments") {
		t.Errorf("an argument: %d %q", code, refused.String())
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
			if strings.Contains(said.String(), door.ErrNotHere.Error()) {
				t.Skip("this system has no Unix socket, and the engine says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
			}
			t.Fatalf("it exited %d before it listened: %q", code, said.String())
		case <-limit:
			t.Fatalf("it did not listen within 10 s: %q", said.String())
		}
	}
	addr := strings.TrimSpace(strings.SplitN(said.String(), "listening at ", 2)[1])
	if want := filepath.Join("skein", door.Folder, door.Name); !strings.HasSuffix(addr, want) {
		t.Errorf("it listens at %s, not under the state folder's %s", addr, want)
	}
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
