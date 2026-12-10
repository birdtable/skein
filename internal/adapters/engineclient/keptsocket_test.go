package engineclient

import (
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// counted is a listener that counts the connections it takes.
type counted struct {
	net.Listener
	n *atomic.Int32
}

func (c counted) Accept() (net.Conn, error) {
	conn, err := c.Listener.Accept()
	if err == nil {
		c.n.Add(1)
	}
	return conn, err
}

// Calls of one process to one socket share a connection: N calls open one
// socket, not N.
//
// What it costs when this fails: a round that reads a fleet makes a
// connection for each of its calls, and the Engine takes and closes them as
// fast as the round asks.
func TestCallsToOneSocketShareAConnection(t *testing.T) {
	t.Parallel()
	state, sockets := testkit.ShortDir(t), testkit.ShortDir(t)
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(sockets, door.Name))
	if err != nil {
		t.Skipf("this system has no Unix socket: %v", err) //nolint:forbidigo // Windows has no Unix socket
	}
	var opened atomic.Int32
	srv := &http.Server{ReadHeaderTimeout: time.Minute, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"contract":` + strconv.Itoa(spec.DoorVersion) + `}`))
	})}
	go func() { _ = srv.Serve(counted{l, &opened}) }()
	t.Cleanup(func() { _ = srv.Close() })
	if err := door.Record(state, l.Addr().String()); err != nil {
		t.Fatal(err)
	}
	c := At(state)
	const calls = 6
	for range calls {
		if err := c.Up(t.Context()); err != nil {
			t.Fatalf("up: %v", err)
		}
	}
	if got := opened.Load(); got != 1 {
		t.Errorf("%d calls opened %d sockets, want 1", calls, got)
	}
}
