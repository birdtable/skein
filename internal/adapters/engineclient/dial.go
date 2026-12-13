package engineclient

// The dial to skein-engine's socket, behind a port of its own.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"time"

	"github.com/birdtable/go-socket/dial"
)

// ErrNotRunning is a local socket that nothing listens on: no file at its
// path, or one that refuses the call. A refusal for permission and the
// caller's own context ending are never this.
var ErrNotRunning = errors.New("nothing listens on the socket")

// callBound keys the bound of the call a dial is made for. The HTTP
// transport dials on a context of its own, without the call's deadline but
// with its values, so a LocalDialer reads the bound from boundOf.
type callBound struct{}

// boundOf is the bound of the call ctx dials for, false where it names
// none.
func boundOf(ctx context.Context) (time.Duration, bool) {
	d, ok := ctx.Value(callBound{}).(time.Duration)
	return d, ok
}

// A LocalDialer reaches a socket on this machine by its path. Local dials
// once: no file at the path, or a connection refused, is ErrNotRunning; a
// permission refused is fs.ErrPermission, and a context that ended is its
// own error. It is loose in one way: skein names no system's error numbers
// (arch.ports.24), so a connection refused is known only as a failed dial
// that is neither of the two kept apart, and any other failed dial is
// ErrNotRunning too (TestAnyOtherFailedDialIsNotRunning). Until dials
// again while the socket is not running, until by, and answers the last
// ErrNotRunning when by passes.
type LocalDialer interface {
	Local(ctx context.Context, addr string) (net.Conn, error)
	Until(ctx context.Context, addr string, by time.Time) (net.Conn, error)
}

// poll is how often Until dials again while nothing listens.
const poll = 100 * time.Millisecond

// Dial is the dial to a Unix socket on this machine.
type Dial struct{}

var _ LocalDialer = Dial{}

// Local dials the socket at addr once. No file at addr, or a dial the
// socket does not take, is ErrNotRunning; a permission refused stays
// fs.ErrPermission, and a context that ended stays its own error, neither
// of them "not running". Any other failed dial is ErrNotRunning, a
// connection refused among them: the port's one looseness, as
// LocalDialer says.
func (Dial) Local(ctx context.Context, addr string) (net.Conn, error) {
	c, err := dial.Local(ctx, addr)
	switch {
	case err == nil:
		return c, nil
	case ctx.Err() != nil:
		return nil, fmt.Errorf("dial %s: %w", addr, ctx.Err())
	case errors.Is(err, fs.ErrPermission):
		return nil, err
	case errors.Is(err, dial.ErrNotRunning) || errors.Is(err, dial.ErrNotSocket) || errors.Is(err, dial.ErrAddress) || errors.Is(err, dial.ErrPathTooLong) || errors.Is(err, fs.ErrNotExist) || dialFailed(err):
		return nil, fmt.Errorf("%w: %s: %w", ErrNotRunning, addr, err)
	}
	return nil, err
}

// Until dials addr until it takes the call, or until by, when it answers
// the last ErrNotRunning. Any other error ends it at once.
func (d Dial) Until(ctx context.Context, addr string, by time.Time) (net.Conn, error) {
	return until(ctx, addr, by, d.Local)
}

// until is Until over local, the one dial it makes again.
func until(ctx context.Context, addr string, by time.Time, local func(context.Context, string) (net.Conn, error)) (net.Conn, error) {
	wait, cancel := context.WithDeadline(ctx, by)
	defer cancel()
	t := time.NewTimer(poll)
	defer t.Stop()
	for {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("dial %s: %w", addr, ctx.Err())
		}
		c, err := local(wait, addr)
		if err == nil {
			return c, nil
		}
		if !errors.Is(err, ErrNotRunning) && wait.Err() == nil {
			return nil, err
		}
		if ctx.Err() == nil && wait.Err() != nil {
			return nil, fmt.Errorf("%w: %s: by %s", ErrNotRunning, addr, by.Format(time.RFC3339))
		}
		t.Reset(poll)
		select {
		case <-wait.Done():
		case <-t.C:
		}
	}
}

// dialFailed is whether err is the dial itself failing, not a context or
// an address that is not a socket's.
func dialFailed(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}
