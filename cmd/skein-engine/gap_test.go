//go:build cgo

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The program, started again, says in the ledger of a fleet it owns that it
// was down, over a span that holds a command run meanwhile, whose own line
// was not recorded.
//
// What it costs when this fails: a command ran with no line of it, and the
// fleet's ledger shows no time in which that could happen.
func TestTheProgramStartedAgainSaysItWasDown(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := placed(map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")})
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
		go func() { done <- run(ctx, nil, getenv, said, noLoop) }()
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
	ran := commandWhileDown(t, getenv)
	addr, stop = start()
	defer stop()
	code, body := get(t, addr, door.LedgerPath+"?fleet=acme")
	if code != http.StatusOK {
		t.Fatalf("acme's ledger: %d %q", code, body)
	}
	for text := range strings.Lines(body) {
		var l ledger.Line
		if err := json.Unmarshal([]byte(text), &l); err != nil {
			t.Fatalf("a line of acme's ledger: %v in %q", err, text)
		}
		if from, to, ok := ledger.DownSpan(l.Reason); ok && l.Action == ledger.Gap {
			if ran.Before(from) || ran.After(to) {
				t.Errorf("the command ran at %s, outside the gap from %s to %s", ran, from, to)
			}
			return
		}
	}
	t.Errorf("acme's ledger: %q, want the time it was down", body)
}

// commandWhileDown sends acme's ledger a line as a command does, with no
// engine up, holds the command to saying it was not recorded, and gives when
// it ran.
func commandWhileDown(t *testing.T, getenv func(string) string) time.Time {
	t.Helper()
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	book := &ledger.Engine{
		Records: func(state string) spec.LedgerRecorder { return engineclient.AtSocket(state) },
		Machine: func() string { return "box" },
		Lost:    func(line string) { said = append(said, line) },
	}
	at := time.Now()
	err = book.Add(t.Context(), d, ledger.Line{Project: "acme", Action: "sent", At: at})
	if !errors.Is(err, spec.ErrEngineDown) || len(said) != 1 {
		t.Fatalf("a line sent with no engine up: %v, said %q, want it said not recorded", err, said)
	}
	return at
}
