package engineclient_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A running engine's answer for its log is the lines its file gives for the
// same moment, with a secret in one taken out by both.
//
// What it costs when this fails: the log read with the engine up and with it
// down tell two stories, or one of them shows a token.
func TestTheLogIsTheSameUpAndDown(t *testing.T) {
	t.Parallel()
	state, sockets := testkit.ShortDir(t), testkit.ShortDir(t)
	dir := door.Dir(state)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	token := "ghp_" + "0123456789abcdefghij0123456789abcdef"
	if err := os.WriteFile(filepath.Join(dir, spec.EngineLogFile), []byte("listening\nasked with "+token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	traces := engineclient.TracesAt(state)
	ctx, cancel := context.WithCancel(context.Background())
	up, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- process.Run(ctx, process.Config{Folder: door.Dir(sockets), Traces: traces,
			Record:    func(addr string) error { return door.Record(state, addr) },
			Listening: func(string) { close(up) }})
	}()
	select {
	case <-up:
	case err := <-done:
		cancel()
		if errors.Is(err, door.ErrNotHere) {
			t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); <-done })
	asked, err := engineclient.AtSocket(state).Log(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	read, err := traces.LogTail(spec.EngineLogLines)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(asked.Lines, read) || len(read) != 2 || read[0] != "listening" || slices.Contains(read, "asked with "+token) {
		t.Errorf("asked %q, read %q", asked.Lines, read)
	}
}
