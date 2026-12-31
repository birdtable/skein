package engineclient

// The hook takes an answer that can allow a tool call, so it asks only a
// socket that is shown to be the engine's: not one another program left
// where the engine's goes.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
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
// system names the answering process (Linux and macOS, as go-socket's peer
// says), the lock's note must name that process too, and a connection it
// names none for is refused. macOS names the server only once it has
// accepted, and none once it has closed, so there and on Linux alike the
// engine is first asked whether it is up, on the connection kept, and the
// process is read after its reply: until then nothing else is sent.
//
// A named pipe (overPipe) is no file, so there is no folder and no
// socket to judge: any account may make a pipe at a name nobody serves. What
// stands in is the pipe's owner, which go-socket's peer reads on the dialling
// side and which alone may make a server end of it: it must be this account,
// as the socket's owner must be.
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
}

var _ LocalDialer = Proven{}

// HookAt is the Client a hook asks, of the engine whose state folder is
// state: AtSocket's, over a Proven dial.
func HookAt(state string) Client {
	c := AtSocket(state)
	c.dial = Proven{Over: Dial{}, Lock: filepath.Join(state, spec.EngineLockName)}
	return c
}

// Answering is the process id of the engine that answers at c's socket, as
// its lock's note names it. It is the hook's Client alone that can say so
// (HookAt). The lock is looked at only after the engine answered, so a look
// never meets one that is still starting.
func (c Client) Answering(ctx context.Context) (int, error) {
	p, ok := c.dial.(Proven)
	if !ok || p.Lock == "" {
		return 0, fmt.Errorf("%w: this client asks no lock", ErrNotTheEngine)
	}
	if err := c.Up(ctx); err != nil {
		return 0, err
	}
	h, held, err := lock.Probe(p.Lock, p.Lock+".note")
	switch {
	case err != nil:
		return 0, err
	case !held:
		return 0, fmt.Errorf("%w: nothing holds its lock %s", spec.ErrEngineDown, p.Lock)
	case h.By == 0:
		return 0, fmt.Errorf("the note of the engine's lock %s names no process", p.Lock)
	}
	return h.By, nil
}

// Local dials addr once through p.Over, and closes a connection it can't
// show to be the engine's, with ErrNotTheEngine.
func (p Proven) Local(ctx context.Context, addr string) (net.Conn, error) {
	c, err := p.Over.Local(ctx, addr)
	return p.keep(c, addr, replyBy(ctx), err)
}

// Until is p.Over's Until, its connection held to the same as Local's.
func (p Proven) Until(ctx context.Context, addr string, by time.Time) (net.Conn, error) {
	c, err := p.Over.Until(ctx, addr, by)
	return p.keep(c, addr, earliest(by, replyBy(ctx)), err)
}

// replyBy is when the engine's reply to whether it is up is given up on: the
// bound of the call ctx dials for, Timeout where it names none, and ctx's own
// deadline where that is sooner.
func replyBy(ctx context.Context) time.Time {
	bound, ok := boundOf(ctx)
	if !ok {
		bound = Timeout
	}
	by := time.Now().Add(bound)
	if d, ok := ctx.Deadline(); ok {
		return earliest(by, d)
	}
	return by
}

// errNoReply is a socket that took the call and gave no reply to whether the
// engine is up, so nothing shows who holds it either way.
var errNoReply = errors.New("no reply to whether the engine is up")

func (p Proven) keep(c net.Conn, addr string, by time.Time, err error) (net.Conn, error) {
	if err != nil {
		return nil, err
	}
	err = p.prove(c, addr, by)
	if err == nil {
		return c, nil
	}
	_ = c.Close() //nolint:errcheck // nothing of the caller's was sent on it
	var slow net.Error
	switch {
	case errors.As(err, &slow) && slow.Timeout():
		// A slow engine is not a down one, nor another program: the call
		// ended at its deadline.
		return nil, fmt.Errorf("%s: %w: %w", addr, context.DeadlineExceeded, err)
	case errors.Is(err, errNoReply):
		return nil, fmt.Errorf("%w: %s: %w", ErrNotRunning, addr, err)
	}
	return nil, fmt.Errorf("%w: %w", ErrNotTheEngine, err)
}

// overPipe is whether c is a named pipe's, as the connection says itself: a
// Unix socket's says "unix". Any other kind is judged as a socket is, by its
// folder and its file, and so refused where it has neither. The address is
// not asked: what reads its spelling is go-socket's listen, a listener the
// hook does not link.
func overPipe(c net.Conn) bool { return c.RemoteAddr().Network() == "pipe" }

// prove is nil where c, dialled at addr, is shown to be the engine's. The
// lock is looked at only after a call was taken, so a look never meets an
// engine that is still starting.
func (p Proven) prove(c net.Conn, addr string, by time.Time) error {
	if !overPipe(c) {
		if _, err := trust.Path(filepath.Dir(addr), trust.PrivateFolder, trust.Who{}); err != nil {
			return err
		}
		if _, err := trust.Path(addr, trust.Socket, trust.Who{}); err != nil {
			return err
		}
	}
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
	h, held, err := lock.Probe(p.Lock, p.Lock+".note")
	switch {
	case err != nil:
		return err
	case !held:
		return fmt.Errorf("nothing holds the engine's lock %s", p.Lock)
	}
	if peer.NamesProcess() && !overPipe(c) {
		if err := askUp(c, by); err != nil {
			return err
		}
		if q, err = peerOf(c); err != nil {
			return err
		}
		if !q.PIDKnown {
			return fmt.Errorf("the system names no process for who answers %s", addr)
		}
	}
	switch {
	case q.PIDKnown && q.PID != h.By:
		return fmt.Errorf("%s is answered by process %d, and the engine's lock is noted as process %d's", addr, q.PID, h.By)
	}
	return nil
}

// askUp asks, on c, whether the engine is up, and reads the reply whole, so
// the server has accepted c and c is left ready for the call. Any reply does:
// the call that follows judges what the engine says.
func askUp(c net.Conn, by time.Time) error {
	if err := c.SetDeadline(by); err != nil {
		return err
	}
	if _, err := io.WriteString(c, "GET "+spec.EngineUpPath+" HTTP/1.1\r\nHost: engine\r\n\r\n"); err != nil {
		return fmt.Errorf("%w: %w", errNoReply, err)
	}
	said := bufio.NewReader(c)
	resp, err := http.ReadResponse(said, nil)
	if err != nil {
		return fmt.Errorf("%w: %w", errNoReply, err)
	}
	_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
	if err := errors.Join(err, resp.Body.Close()); err != nil {
		return fmt.Errorf("%w: %w", errNoReply, err)
	}
	if said.Buffered() > 0 {
		return fmt.Errorf("%s sent more than its reply", c.RemoteAddr())
	}
	return c.SetDeadline(time.Time{})
}
