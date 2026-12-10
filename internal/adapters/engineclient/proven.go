package engineclient

// The hook takes an answer that can allow a tool call, so it asks only a
// socket that is shown to be the engine's: not one another program left
// where the engine's goes.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-socket/peer"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrNotTheEngine is a socket that takes a call and is not shown to be
// skein-engine's. Nothing is sent on it.
var ErrNotTheEngine = errors.New("the socket is not shown to be skein-engine's")

// Proven is a LocalDialer that keeps a connection only where the socket's
// folder is this account's alone, the socket is this account's, the program
// answering runs as this account, and the engine's lock is held. Where the
// system names the answering process (Linux alone, as go-socket's peer
// says), the lock's note must name that process too.
//
// It does not keep out a program of this same account that can write
// skein's state folder: while no engine runs, that program can take the
// lock itself and listen.
type Proven struct {
	// Over is the dial it keeps or closes.
	Over LocalDialer
	// Lock is the engine's lock file.
	Lock string
	// peerOf is go-socket's peer.PeerOf, handed in by tests.
	peerOf func(net.Conn) (peer.Peer, error)
	// probe is go-files' lock.Probe, handed in by tests.
	probe func(path, note string) (lock.Held, bool, error)
}

var _ LocalDialer = Proven{}

// HookAt is the Client a hook asks, of the engine whose state folder is
// state: AtSocket's, over a Proven dial.
func HookAt(state string) Client {
	c := AtSocket(state)
	c.dial = Proven{Over: Dial{}, Lock: filepath.Join(state, spec.EngineLockName)}
	return c
}

// Local dials addr once through p.Over, and closes a connection it can't
// show to be the engine's, with ErrNotTheEngine.
func (p Proven) Local(ctx context.Context, addr string) (net.Conn, error) {
	c, err := p.Over.Local(ctx, addr)
	return p.keep(c, addr, err)
}

// Until is p.Over's Until, its connection held to the same as Local's.
func (p Proven) Until(ctx context.Context, addr string, by time.Time) (net.Conn, error) {
	c, err := p.Over.Until(ctx, addr, by)
	return p.keep(c, addr, err)
}

func (p Proven) keep(c net.Conn, addr string, err error) (net.Conn, error) {
	if err != nil {
		return nil, err
	}
	if err := p.prove(c, addr); err != nil {
		_ = c.Close() //nolint:errcheck // nothing was sent on it
		return nil, fmt.Errorf("%w: %w", ErrNotTheEngine, err)
	}
	return c, nil
}

// prove is nil where c, dialled at addr, is shown to be the engine's. The
// lock is looked at only after a call was taken, so a look never meets an
// engine that is still starting. Who answers is asked of each connection;
// the folder, the socket and the lock are proved once for the socket file
// this process sees (proofs).
func (p Proven) prove(c net.Conn, addr string) error {
	me, err := trust.Account()
	if err != nil {
		return err
	}
	peerOf := p.peerOf
	if peerOf == nil {
		peerOf = peer.PeerOf
	}
	q, err := peerOf(c)
	if err != nil {
		return err
	}
	if q.User != me {
		return fmt.Errorf("%s is answered by account %q, not this one, %q", addr, q.User, me)
	}
	by, err := p.proved(addr)
	if err != nil {
		return err
	}
	if q.PIDKnown && q.PID != by {
		return fmt.Errorf("%s is answered by process %d, and the engine's lock is noted as process %d's", addr, q.PID, by)
	}
	return nil
}

// proofs is what this process has proved of each socket, by its path and
// the engine's lock: the files as they were when proved, and the process the
// lock's note named. A hook asks a socket several times in one run, and each
// proof walks the folder and the socket and probes the lock.
var proofs sync.Map //nolint:gochecknoglobals // one proof per socket for the process, as every dial of it shares it

// proofKey is a socket's path and the engine's lock that proves it.
type proofKey struct{ lock, addr string }

// proof is one socket's proof: its folder and the socket as Lstat saw them
// before they were proved, and the lock's noted process.
type proof struct {
	folder, socket os.FileInfo
	by             int
}

// proved is the process the engine's lock is noted as, where addr's folder
// is this account's alone, the socket is this account's and the lock is
// held. It proves them again whenever the folder or the socket is not the
// file proved, or its mode or time has moved: an engine started again
// listens on a new socket file.
func (p Proven) proved(addr string) (int, error) {
	key := proofKey{lock: p.Lock, addr: addr}
	folder, ferr := os.Lstat(filepath.Dir(addr))
	socket, serr := os.Lstat(addr)
	if ferr == nil && serr == nil {
		if v, ok := proofs.Load(key); ok {
			if was, ok := v.(proof); ok && same(was.folder, folder) && same(was.socket, socket) {
				return was.by, nil
			}
		}
	}
	if _, err := trust.Path(filepath.Dir(addr), trust.PrivateFolder, trust.Who{}); err != nil {
		return 0, err
	}
	if _, err := trust.Path(addr, trust.Socket, trust.Who{}); err != nil {
		return 0, err
	}
	probe := p.probe
	if probe == nil {
		probe = lock.Probe
	}
	h, held, err := probe(p.Lock, p.Lock+".note")
	switch {
	case err != nil:
		return 0, err
	case !held:
		return 0, fmt.Errorf("nothing holds the engine's lock %s", p.Lock)
	}
	if ferr == nil && serr == nil {
		proofs.Store(key, proof{folder: folder, socket: socket, by: h.By})
	}
	return h.By, nil
}

// same is whether b is the file a was, unchanged in mode and time.
func same(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Mode() == b.Mode() && a.ModTime().Equal(b.ModTime())
}
