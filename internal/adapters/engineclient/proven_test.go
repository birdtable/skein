package engineclient

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-socket/peer"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// planted is a state folder with a listener where the engine's socket goes,
// and a channel of every byte a caller sends it.
func planted(t *testing.T, open bool) (string, <-chan []byte) {
	t.Helper()
	state := testkit.ShortDir(t)
	folder := filepath.Join(state, spec.EngineSocketFolder)
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	addr, l := answering(t, folder)
	if err := os.WriteFile(filepath.Join(folder, spec.EngineSocketRecord), []byte(addr), 0o600); err != nil {
		t.Fatal(err)
	}
	if open {
		if err := os.Chmod(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sent := make(chan []byte, 8)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go replying(c, sent, nil)
		}
	}()
	return state, sent
}

// replying sends on sent the first byte a caller sends on c, none where it
// sends nothing, and answers each request that follows, calling before first.
func replying(c net.Conn, sent chan<- []byte, before func()) {
	defer func() { _ = c.Close() }()
	said := bufio.NewReader(c)
	first, _ := said.Peek(1)
	sent <- bytes.Clone(first)
	for {
		r, err := http.ReadRequest(said)
		if err != nil {
			return
		}
		_ = r.Body.Close()
		if before != nil {
			before()
		}
		if _, err := io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n{}"); err != nil {
			return
		}
	}
}

// held takes the engine's lock of state, as a running engine holds it.
func held(t *testing.T, state string) {
	t.Helper()
	path := filepath.Join(state, spec.EngineLockName)
	l, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() })
	if err := l.Note(nil); err != nil {
		t.Fatal(err)
	}
}

// refused holds err to a socket not shown to be the engine's.
func refused(t *testing.T, err error) {
	t.Helper()
	if errors.Is(err, errors.ErrUnsupported) {
		t.Skip("this system can't say who answers, so the hook takes no socket") //nolint:forbidigo // Windows names no peer of a Unix socket
	}
	if !errors.Is(err, ErrNotTheEngine) || !errors.Is(err, spec.ErrEngineDown) {
		t.Fatalf("%v, want a socket that is not the engine's, read as engine down", err)
	}
}

// A socket another program left where the engine's goes, with no engine
// holding the lock, is refused, and the hook's question never reaches it.
//
// What it costs when this fails: any program that can make that file
// answers "allow" to every tool call.
func TestAPlantedSocketIsRefusedAndToldNothing(t *testing.T) {
	t.Parallel()
	state, sent := planted(t, false)
	_, err := HookAt(state).AskHook(t.Context(), spec.HookAsk{Contract: spec.DoorVersion})
	refused(t, err)
	if b := <-sent; len(b) != 0 {
		t.Errorf("the planted socket was sent %q", b)
	}
}

// With the lock held, a socket in a folder others can reach, one another
// account answers, and one a process other than the lock's answers are each
// refused; the engine's own is kept. An address that is in no folder, a
// pipe's name, has none for others to reach.
//
// What it costs when this fails: the hook believes a socket another account
// could have made, or refuses the engine itself.
func TestOnlyTheEnginesSocketIsKept(t *testing.T) {
	t.Parallel()
	me := func(change func(*peer.Peer)) func(net.Conn) (peer.Peer, error) {
		return func(c net.Conn) (peer.Peer, error) {
			p, err := peer.PeerOf(c)
			change(&p)
			return p, err
		}
	}
	for name, tc := range map[string]struct {
		open   bool
		peerOf func(net.Conn) (peer.Peer, error)
		kept   bool
	}{
		"the engine's":    {kept: true},
		"an open folder":  {open: true},
		"another account": {peerOf: me(func(p *peer.Peer) { p.User = peer.Unix(4_000_000) })},
		"another process": {peerOf: me(func(p *peer.Peer) { p.PID, p.PIDKnown = 1, true })},
		"the lock's own":  {peerOf: me(func(p *peer.Peer) { p.PID, p.PIDKnown = os.Getpid(), true }), kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state, _ := planted(t, tc.open)
			held(t, state)
			c := HookAt(state)
			p := Proven{Over: Dial{}, Lock: filepath.Join(state, spec.EngineLockName), peerOf: tc.peerOf}
			addr, err := c.where()
			if err != nil {
				t.Fatal(err)
			}
			conn, err := p.Local(t.Context(), addr)
			if inNoFolder := name == "an open folder" && listen.IsPipe(addr); !tc.kept && !inNoFolder {
				refused(t, dialErr(addr, err))
				return
			}
			if errors.Is(err, errors.ErrUnsupported) {
				t.Skip("this system can't say who answers") //nolint:forbidigo // Windows names no peer of a Unix socket
			}
			if err != nil {
				t.Fatal(err)
			}
			_ = conn.Close()
		})
	}
}

// The Engine's own door, at whatever address go-socket gives it on this
// system, a socket's path or a pipe's name, is kept while the Engine's lock
// is held, and the hook's question is answered through it; the same door
// with no lock held, and the same door answered by another account, are
// refused.
//
// What it costs when this fails: on a system whose door is a pipe the hook
// refuses the Engine itself and every tool call with it, or it takes a pipe
// any account made at the name while no Engine ran.
func TestTheEnginesOwnDoorIsKeptAtTheAddressGoSocketGives(t *testing.T) {
	t.Parallel()
	c, state := served(t)
	addr, err := recorded(door.RecordFile(state))
	if err != nil {
		t.Fatal(err)
	}
	if want, err := listen.Local(filepath.Dir(addr), door.Name); err == nil && listen.IsPipe(want) != listen.IsPipe(addr) {
		t.Fatalf("the door is at %s, and go-socket gives %s here", addr, want)
	}
	p := Proven{Over: Dial{}, Lock: filepath.Join(state, spec.EngineLockName)}
	if conn, err := p.Local(t.Context(), addr); err == nil {
		_ = conn.Close()
		t.Fatal("the door was kept with nothing holding the Engine's lock")
	} else {
		refused(t, dialErr(addr, err))
	}
	held(t, state)
	conn, err := p.Local(t.Context(), addr)
	if err != nil {
		t.Fatalf("the Engine's own door, its lock held: %v", err)
	}
	if overPipe(conn) != listen.IsPipe(addr) {
		t.Errorf("the connection to %s says pipe: %v, and go-socket says %v of its address", addr, overPipe(conn), listen.IsPipe(addr))
	}
	_ = conn.Close()
	other := p
	other.peerOf = func(net.Conn) (peer.Peer, error) { return peer.Peer{User: "another-account"}, nil }
	if conn, err := other.Local(t.Context(), addr); err == nil {
		_ = conn.Close()
		t.Error("a door another account answers was kept")
	} else {
		refused(t, dialErr(addr, err))
	}
	if err := c.Up(t.Context()); err != nil {
		t.Errorf("Up through the door: %v", err)
	}
	if err := HookAt(state).Up(t.Context()); err != nil {
		t.Errorf("Up through the proven dial: %v", err)
	}
}

// Where the system names the process that answers, a connection it names none
// for is refused: a peer that has closed its end has none on macOS.
//
// What it costs when this fails: a program that answers and hangs up is taken
// for the engine.
func TestAPeerWithNoProcessIsRefusedWhereTheSystemNamesOne(t *testing.T) {
	t.Parallel()
	if !peer.NamesProcess() {
		t.Skip("this system names no process for a socket's peer") //nolint:forbidigo // Windows names none
	}
	state, _ := planted(t, false)
	held(t, state)
	p := Proven{Over: Dial{}, Lock: filepath.Join(state, spec.EngineLockName), peerOf: func(c net.Conn) (peer.Peer, error) {
		q, err := peer.PeerOf(c)
		q.PID, q.PIDKnown = 0, false
		return q, err
	}}
	addr, err := HookAt(state).where()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := p.Local(t.Context(), addr)
	if err == nil {
		_ = conn.Close()
		t.Fatal("kept a connection whose process the system did not name")
	}
	refused(t, dialErr(addr, err))
}

// The answering process is read only once the engine has replied: before it
// has accepted, macOS names whoever last used the listening socket.
//
// What it costs when this fails: the hook refuses the right engine, and every
// tool call with it.
func TestTheProcessIsReadAfterTheEnginesReply(t *testing.T) {
	t.Parallel()
	if !peer.NamesProcess() {
		t.Skip("this system names no process for a socket's peer") //nolint:forbidigo // Windows names none
	}
	state := testkit.ShortDir(t)
	folder := filepath.Join(state, spec.EngineSocketFolder)
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	addr, l := answering(t, folder)
	held(t, state)
	var replied atomic.Bool
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		replying(c, make(chan []byte, 1), func() { replied.Store(true) })
	}()
	p := Proven{Over: Dial{}, Lock: filepath.Join(state, spec.EngineLockName), peerOf: func(c net.Conn) (peer.Peer, error) {
		q, err := peer.PeerOf(c)
		if !replied.Load() {
			q.PID, q.PIDKnown = 1, true
		}
		return q, err
	}}
	conn, err := p.Local(t.Context(), addr)
	if err != nil {
		t.Fatalf("the engine's own socket: %v", err)
	}
	_ = conn.Close()
}

// A socket that takes the call and gives no reply in the call's time is slow,
// never another program's: the hook then answers alone, where it would refuse.
//
// What it costs when this fails: every tool call is refused while the engine
// is busy.
func TestNoReplyInTimeIsNotAnotherPrograms(t *testing.T) {
	t.Parallel()
	if !peer.NamesProcess() {
		t.Skip("this system asks for no reply before the call") //nolint:forbidigo // Windows names no process
	}
	state := testkit.ShortDir(t)
	folder := filepath.Join(state, spec.EngineSocketFolder)
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	addr, _ := answering(t, folder) // listens, and never accepts
	held(t, state)
	ctx := context.WithValue(t.Context(), callBound{}, 100*time.Millisecond)
	_, err := Proven{Over: Dial{}, Lock: filepath.Join(state, spec.EngineLockName)}.Local(ctx, addr)
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrNotTheEngine) {
		t.Fatalf("%v, want a deadline, and never a socket that is not the engine's", err)
	}
}
