package engineclient

import (
	"net"
	"net/http"
	"strconv"
	"strings"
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
		if r.URL.Path == spec.EngineInboxHeldPath || r.URL.Path == spec.EngineLaunchReadPath || r.URL.Path == spec.EngineLedgerPath {
			n.Add(1)
		}
		if r.URL.Path == spec.EngineLedgerPath {
			w.Header().Set("Trailer", spec.EngineLedgerEnd)
			_, _ = w.Write([]byte("line\n"))
			w.Header().Set(spec.EngineLedgerEnd, spec.EngineLedgerWhole)
			return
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

// The worker also asks every agent's launch row and the fleet's ledger on
// each round; both are kept for the same few seconds, the ledger by the
// question it was asked (its machine and the line it reads after), and a
// write this process makes drops both.
//
// What it costs when this fails: a quiet fleet's worker makes a hundred
// and more launch and ledger calls a minute that change nothing.
func TestAWorkersLaunchAndLedgerReadsAskTheEngineOnceAWhile(t *testing.T) { //nolint:paralleltest // it names the process's asker, a global
	prev := who
	t.Cleanup(func() { who = prev; forget() })
	forget()
	c, n := heldCounted(t)
	launch := func() {
		t.Helper()
		if _, _, err := c.Launch(t.Context(), "acme", "builder-2"); err != nil {
			t.Log(err)
		}
	}
	ledger := func(after uint64) string {
		t.Helper()
		var b strings.Builder
		if err := c.LedgerAfter(t.Context(), "acme", "box", after, &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	who = func() string { return "skein status" }
	launch()
	launch()
	ledger(0)
	ledger(0)
	if n.Load() != 4 {
		t.Fatalf("a command's four reads made %d calls, want 4", n.Load())
	}
	who = func() string { return workerAsker }
	n.Store(0)
	for range 5 {
		launch()
		if got := ledger(0); got != "line\n" {
			t.Fatalf("a kept ledger read gave %q, want its line", got)
		}
	}
	ledger(7)
	if n.Load() != 3 {
		t.Fatalf("a worker's launch and ledger reads made %d calls, want 3 (one launch, the ledger from 0 and from 7)", n.Load())
	}
	if err := c.HoldNote(t.Context(), spec.HeldNote{}); err != nil {
		t.Fatal(err)
	}
	launch()
	ledger(0)
	if n.Load() != 5 {
		t.Fatalf("reads after the worker's own write made %d calls in all, want 5", n.Load())
	}
}
