package engineclient

import (
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// heldCounted is a client of a socket that answers every call with an empty
// answer in this binary's contract and counts the calls to reads.
func heldCounted(t *testing.T) (Client, *atomic.Int64) {
	t.Helper()
	sock := testkit.ShortDir(t) + "/s"
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock)
	if err != nil {
		t.Skip("no Unix socket here") //nolint:forbidigo // Windows has no Unix socket
	}
	var n atomic.Int64
	srv := &http.Server{ReadHeaderTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == spec.EngineInboxHeldPath {
			n.Add(1)
		}
		_, _ = w.Write([]byte(`{"contract":` + strconv.Itoa(spec.DoorVersion) + `}`))
	})}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return New(sock, Dial{}), &n
}

// The worker's rounds ask each agent's held inbox again and again; a worker
// asks the Engine once for it a few seconds, and a write it makes is read
// at once. Any other process asks every time.
//
// What it costs when this fails: a quiet fleet's workers make hundreds of
// door calls a minute and the Engine never has a quiet moment.
func TestAWorkersRepeatedReadsAskTheEngineOnceAWhile(t *testing.T) { //nolint:paralleltest // it names the process's asker, a global
	prev := who
	t.Cleanup(func() { who = prev; forget() })
	forget()
	c, n := heldCounted(t)
	ask := func() {
		t.Helper()
		if _, err := c.HeldNotes(t.Context(), "acme", "box", "builder-2"); err != nil {
			t.Fatal(err)
		}
	}
	who = func() string { return "skein status" }
	ask()
	ask()
	if n.Load() != 2 {
		t.Fatalf("a command's two reads made %d calls, want 2", n.Load())
	}
	who = func() string { return workerAsker }
	n.Store(0)
	for range 5 {
		ask()
	}
	if n.Load() != 1 {
		t.Fatalf("a worker's five reads made %d calls, want 1", n.Load())
	}
	if err := c.HoldNote(t.Context(), spec.HeldNote{}); err != nil {
		t.Fatal(err)
	}
	ask()
	if n.Load() != 2 {
		t.Fatalf("a read after the worker's own write made %d calls in all, want 2", n.Load())
	}
}
