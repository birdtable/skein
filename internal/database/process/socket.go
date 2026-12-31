package process

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"sync"
	"time"

	"github.com/birdtable/go-files/trust"
	filewrite "github.com/birdtable/go-files/write"
	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-socket/peer"

	"github.com/birdtable/skein/internal/database/socket"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// listenLocal listens in folder, made private, to this account alone: the
// socket 0600, and a connection from any other account closed as it is
// accepted. A socket a killed run left there is replaced: the caller holds
// the user's one lock.
func listenLocal(ctx context.Context, folder string) (*listen.Listener, error) {
	me, err := trust.Account()
	if err != nil {
		return nil, fmt.Errorf("skein-database's socket: the account it runs as can't be read: %w", err)
	}
	if !filepath.IsAbs(folder) {
		return nil, fmt.Errorf("skein-database's socket folder %q is not an absolute path", folder)
	}
	folder = filepath.Clean(folder)
	if _, err := listen.Local(folder, spec.DatabaseSocketName); err != nil {
		return nil, err
	}
	dir, err := private(folder)
	if err != nil {
		return nil, fmt.Errorf("skein-database's socket folder %s: %w", folder, err)
	}
	addr, err := listen.Local(dir, spec.DatabaseSocketName)
	if err != nil {
		return nil, err
	}
	// A pipe has no mode and goes with its process.
	var opts []listen.ListenOption
	if !listen.IsPipe(addr) {
		opts = append(opts, listen.SocketMode(0o600), listen.ReplaceEvenIfBusy())
	}
	setup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	l, err := listen.Listen(setup, addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("skein-database's socket in %s: %w", dir, err)
	}
	l.Listener = peer.Listener(l.Listener, peer.Principals(me), nil)
	return l, nil
}

// record writes addr where every client reads it, in the state folder.
func record(state, addr string) error {
	dir, err := private(filepath.Join(state, spec.DatabaseSocketFolder))
	if err != nil {
		return fmt.Errorf("skein-database's folder: %w", err)
	}
	file := filepath.Join(dir, spec.DatabaseSocketRecord)
	if err := filewrite.File(file, []byte(addr+"\n"), filewrite.Mode(0o600)); err != nil {
		return fmt.Errorf("skein-database's socket record: %w", err)
	}
	return nil
}

// private is folder made, or found, for this account alone.
func private(folder string) (string, error) {
	root, err := trust.MkdirPrivate(folder, trust.Who{})
	if err != nil {
		return "", err
	}
	return root.Name(), root.Close()
}

// connections holds the process for as long as each connection is open, a
// request in it or not.
type connections struct {
	net.Listener
	hold   func() (release func())
	engine *engine
}

func (c connections) Accept() (net.Conn, error) {
	conn, err := c.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &connection{Conn: conn, release: sync.OnceFunc(c.hold()), engine: c.engine}, nil
}

type connection struct {
	net.Conn
	release func()
	engine  *engine

	// The engine's lock guards these two.
	gone   func() // set once a write was granted on it
	closed bool
}

func (c *connection) Close() error {
	defer c.release()
	defer c.engine.close(c)
	return c.Conn.Close()
}

// peerContext adds to a connection's context the connection and, on a system
// that names the process at its other end, that process: 0 where it gave none
// for this one, so the sender's own word is not taken in its place.
func peerContext(ctx context.Context, c net.Conn) context.Context {
	if held, ok := c.(*connection); ok {
		ctx = context.WithValue(ctx, connectionKey{}, held)
		c = held.Conn
	}
	if !peer.NamesProcess() {
		return ctx
	}
	p, err := peer.PeerOf(c)
	if err != nil || !p.PIDKnown {
		return socket.WithPeer(ctx, 0)
	}
	return socket.WithPeer(ctx, p.PID)
}

// closed is err, nil where it says only that what is closed was closed.
func closed(err error) error {
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}
