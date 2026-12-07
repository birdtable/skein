//go:build cgo

package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// The program, started again, says in the ledger of a fleet it owns that it
// was down.
//
// What it costs when this fails: the engine is built to say it and the
// program never asks it to, so no fleet's ledger shows the time.
func TestTheProgramStartedAgainSaysItWasDown(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")}
	getenv := func(k string) string { return env[k] }
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// start runs the program until stop, and gives its socket.
	start := func() (string, func()) {
		ctx, cancel := context.WithCancel(t.Context())
		said := &syncBuffer{wrote: make(chan struct{}, 1)}
		done := make(chan int, 1)
		go func() { done <- run(ctx, nil, getenv, said) }()
		if !listens(t, said, done) {
			t.Fatal("no database in this build")
		}
		addr := listeningAt(said.String())
		return addr, func() { cancel(); stopped(t, done, said, addr) }
	}
	addr, stop := start()
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own: %d", code)
	}
	stop()
	addr, stop = start()
	defer stop()
	if code, body := get(t, addr, door.LedgerPath+"?fleet=acme"); code != http.StatusOK || !strings.Contains(body, "skein-engine down from ") {
		t.Errorf("acme's ledger: %d %q, want the time it was down", code, body)
	}
}
