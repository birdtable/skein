// Package socket answers the Write and Approvals handlers on a local socket
// beside the owner's state folder, for a second approver: another OS account on
// the same machine, with no server to reach. The caller's account is the
// principal, as the kernel recorded it when the caller connected, read before
// a byte of the call is, so a local web page can't forge it, and nothing the
// caller sends names who it is. HTTP on loopback with the token stays for
// browsers.
//
// go-socket's listen makes the socket and go-files' trust checks its folder
// first, as listen asks of its caller; the peer is read by the Peer handed
// in, osuser's, which asks go-socket's peer. This package holds only where
// the socket is, its folder's mode, the principal handed to the handlers and
// the words of a refusal. Who listens is the caller's: the watch, and skein view
// while it runs.
package socket

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The socket's place and modes: a folder beside the state folder only its
// owner and the group may enter, and a socket only they may connect to.
const (
	Suffix     = "-socket"
	Name       = "approvals.sock"
	FolderMode = fs.FileMode(0o750)
	Mode       = fs.FileMode(0o660)
)

// ErrNotHere is the socket asked of a system with no Unix socket, Windows.
var ErrNotHere = fmt.Errorf("the approvals socket is a Unix socket, which this system does not have: %w", errors.ErrUnsupported)

// Config is what a listener of the socket hands in.
type Config struct {
	// State is the owner's state folder, absolute.
	State string
	// Group is the group whose members may connect, as machine.toml names it.
	Group string
	// Peer is who called, as the kernel recorded it: osuser's Peer.
	Peer func(net.Conn) (spec.Principal, error)
	// Handler answers the Write and Approvals calls.
	Handler http.Handler
	// Refused, when not nil, is told of each caller refused, and why.
	Refused func(error)
}

// A Socket is the listening socket and what answers on it.
type Socket struct {
	l       *listen.Listener
	handler http.Handler
	peer    func(net.Conn) (spec.Principal, error)
	refused func(error)
}

// Dir is the socket's folder for the state folder state: beside it, named
// after it, never inside, since the state folder is its owner's alone (0700)
// and a second account must search every folder above the socket. Its caller
// makes it before Listen, for Config.Group with FolderMode (dirs.MkdirGroup):
// this package touches no file but the socket, which go-socket makes.
func Dir(state string) string { return filepath.Clean(state) + Suffix }

// Listen makes the socket in Dir(c.State), once trust passes the folder and
// every folder above it: the socket 0660 and c.Group's. A live socket there,
// or a file that is not one, is refused and left as it is.
func Listen(ctx context.Context, c Config) (*Socket, error) {
	if c.Peer == nil || c.Handler == nil || c.Group == "" || !filepath.IsAbs(c.State) {
		return nil, errors.New("the approvals socket needs an absolute state folder, a group, a reader of the peer and a handler")
	}
	addr, err := listen.Local(Dir(c.State), Name)
	if err != nil {
		return nil, err
	}
	if isPipe(addr) {
		return nil, ErrNotHere
	}
	dir, err := trust.Path(Dir(c.State), trust.Folder, trust.Who{})
	if err != nil {
		return nil, fmt.Errorf("the approvals socket's folder %s is not safe to listen in: %w", Dir(c.State), err)
	}
	if addr, err = listen.Local(dir, Name); err != nil {
		return nil, err
	}
	setup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	l, err := listen.Listen(setup, addr, listen.SocketMode(Mode), listen.SocketGroup(c.Group))
	if errors.Is(err, errors.ErrUnsupported) {
		return nil, fmt.Errorf("%w: %w", ErrNotHere, err)
	}
	if err != nil {
		return nil, fmt.Errorf("the approvals socket in %s: %w", dir, err)
	}
	return &Socket{l: l, handler: c.Handler, peer: c.Peer, refused: c.Refused}, nil
}

// isPipe is whether addr, as listen.Local gives it, is a named pipe's:
// Windows', where a Unix socket's path is on every other system.
func isPipe(addr string) bool { return strings.HasPrefix(addr, `\\.\pipe\`) }

// Serve answers calls until ctx ends, then closes the socket, which removes
// it. A call open 5 seconds past ctx's end is cut.
func (s *Socket) Serve(ctx context.Context) error {
	o := listen.Options{Grace: 5 * time.Second, ReadHeaderTimeout: 10 * time.Second, KeepAlive: time.Minute, ConnContext: s.caller}
	err := listen.Serve(ctx, []*listen.Listener{s.l}, listen.Same(guard(s.handler)), o)
	return errors.Join(err, s.l.Close())
}

// Addr is the socket's path.
func (s *Socket) Addr() string { return s.l.Addr().String() }

// Close closes a socket never served, removing it; Serve closes its own. A
// second Close says what the first said.
func (s *Socket) Close() error { return s.l.Close() }
