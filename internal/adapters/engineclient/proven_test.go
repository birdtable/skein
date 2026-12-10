package engineclient

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-socket/peer"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// planted is a state folder with a listener where the engine's socket goes,
// and a channel of every byte a caller sends it.
func planted(t *testing.T, mode os.FileMode) (string, <-chan []byte) {
	t.Helper()
	state := testkit.ShortDir(t)
	folder := filepath.Join(state, spec.EngineSocketFolder)
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	addr := filepath.Join(folder, spec.EngineSocketName)
	l := listening(t, addr)
	if err := os.WriteFile(filepath.Join(folder, spec.EngineSocketRecord), []byte(addr), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(folder, mode); err != nil {
		t.Fatal(err)
	}
	sent := make(chan []byte, 8)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			b := make([]byte, 1)
			n, _ := c.Read(b)
			sent <- b[:n]
			_ = c.Close()
		}
	}()
	return state, sent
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
	state, sent := planted(t, 0o700)
	_, err := HookAt(state).AskHook(t.Context(), spec.HookAsk{Contract: spec.DoorVersion})
	refused(t, err)
	if b := <-sent; len(b) != 0 {
		t.Errorf("the planted socket was sent %q", b)
	}
}

// With the lock held, a socket whose folder others can reach, one another
// account answers, and one a process other than the lock's answers are each
// refused; the engine's own is kept.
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
		mode   os.FileMode
		peerOf func(net.Conn) (peer.Peer, error)
		kept   bool
	}{
		"the engine's":    {mode: 0o700, kept: true},
		"an open folder":  {mode: 0o755},
		"another account": {mode: 0o700, peerOf: me(func(p *peer.Peer) { p.User = peer.Unix(4_000_000) })},
		"another process": {mode: 0o700, peerOf: me(func(p *peer.Peer) { p.PID, p.PIDKnown = 1, true })},
		"the lock's own":  {mode: 0o700, peerOf: me(func(p *peer.Peer) { p.PID, p.PIDKnown = os.Getpid(), true }), kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			state, _ := planted(t, tc.mode)
			held(t, state)
			c := HookAt(state)
			p := Proven{Over: Dial{}, Lock: filepath.Join(state, spec.EngineLockName), peerOf: tc.peerOf}
			addr, err := c.where()
			if err != nil {
				t.Fatal(err)
			}
			conn, err := p.Local(t.Context(), addr)
			if !tc.kept {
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

// A process that dials the engine's socket again proves its folder, the
// socket and the lock once, and asks who answers at every connection; a
// socket made again, as an engine started again makes it, is proved again.
//
// What it costs when this fails: every call a hook makes walks the folder
// and probes the lock again, and the hook's 1.4 s goes on proofs.
func TestASocketIsProvedOnceAndAskedWhoAnswersEachTime(t *testing.T) {
	t.Parallel()
	state, _ := planted(t, 0o700)
	held(t, state)
	addr, err := HookAt(state).where()
	if err != nil {
		t.Fatal(err)
	}
	probes, asks := 0, 0
	p := Proven{
		Over: Dial{}, Lock: filepath.Join(state, spec.EngineLockName),
		peerOf: func(c net.Conn) (peer.Peer, error) { asks++; return peer.PeerOf(c) },
		probe:  func(path, note string) (lock.Held, bool, error) { probes++; return lock.Probe(path, note) },
	}
	dial := func() {
		t.Helper()
		c, err := p.Local(t.Context(), addr)
		if errors.Is(err, errors.ErrUnsupported) {
			t.Skip("this system can't say who answers") //nolint:forbidigo // Windows names no peer of a Unix socket
		}
		if err != nil {
			t.Fatal(err)
		}
		_ = c.Close()
	}
	dial()
	dial()
	if probes != 1 || asks != 2 {
		t.Errorf("two dials of one socket: the lock probed %d times, who answers asked %d times; want 1 and 2", probes, asks)
	}
	if err := os.Remove(addr); err != nil {
		t.Fatal(err)
	}
	listening(t, addr)
	dial()
	if probes != 2 {
		t.Errorf("a socket made again was not proved again: the lock probed %d times, want 2", probes)
	}
}
