// Package door is skein-engine's socket: a Unix socket in a folder only its
// owner may enter, or, where go-socket gives a named pipe's address for that
// folder, a pipe only this account may open, which answers "are you up" with the contract the engine
// speaks, spec.DoorVersion, and takes "own this fleet", "let it go" and
// the read of what the engine owns, which a Keeper answers. go-files' trust
// makes the folder private, or refuses one that is not, go-socket's listen
// makes the socket in it, and go-socket's peer closes a connection from
// another account before a byte of it is read. This package holds where the socket is,
// its modes and its messages; routes.go holds the calls.
package door

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/trust"
	filewrite "github.com/birdtable/go-files/write"
	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-socket/peer"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The socket's place and modes. A socket's path is held to about 104 bytes
// on macOS and 108 on Linux, so the folder is short: Dir of skein's sockets
// folder, never of the state folder.
const (
	Folder     = spec.EngineSocketFolder
	Name       = spec.EngineSocketName
	FolderMode = fs.FileMode(0o700)
	Mode       = fs.FileMode(0o600)
)

// ErrNotHere is the socket asked of a system go-socket listens on in no
// way. Open gives it on none today: where there is no Unix socket the door
// is a named pipe.
var ErrNotHere = fmt.Errorf("skein-engine's socket is a Unix socket, which this system does not have: %w", errors.ErrUnsupported)

// Dir is the socket's folder under skein's sockets folder sockets.
func Dir(sockets string) string { return filepath.Join(sockets, Folder) }

// RecordFile is the file in skein's state folder state that holds the
// socket's path, where every client reads it: the Engine alone chose the
// folder, from its own environment, which a client's need not share.
func RecordFile(state string) string {
	return filepath.Join(state, Folder, spec.EngineSocketRecord)
}

// Record writes the socket's path addr to RecordFile(state), 0600, in a
// folder made private where it is not there and refused where another
// account may enter it, so no other account can point a client elsewhere.
func Record(state, addr string) error {
	file := RecordFile(state)
	root, err := trust.MkdirPrivate(filepath.Dir(file), trust.Who{})
	if err != nil {
		return fmt.Errorf("the folder of skein-engine's socket record %s: %w", filepath.Dir(file), err)
	}
	if err := root.Close(); err != nil {
		return err
	}
	if err := filewrite.File(file, []byte(addr+"\n"), filewrite.Mode(Mode)); err != nil {
		return fmt.Errorf("skein-engine's socket record %s: %w", file, err)
	}
	return nil
}

// RecordStop writes s beside the socket's record in state, whose folder
// Record made private: how the engine's last run ended, for a client that
// finds it down.
func RecordStop(state string, s spec.EngineStop) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	file := filepath.Join(state, Folder, spec.EngineStopFile)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := filewrite.File(file, append(b, '\n'), filewrite.Mode(Mode)); err != nil {
		return fmt.Errorf("skein-engine's last stop %s: %w", file, err)
	}
	return nil
}

// A Door is the listening socket and the Keeper its calls reach.
type Door struct {
	l *listen.Listener
	k Keeper
	c *commands
	// in is what it holds in memory (inside.go).
	in *Inside
	// calls is who calls it (callers.go).
	calls *callers
	stats *routeStats
	// taken, when not nil, is told a person's stop was taken (Taken).
	taken func()
}

// An Option is one thing Open's caller says of its own start.
type Option func(*start)

// start is what the options said.
type start struct{ alone bool }

// Alone is the caller's word that it holds the Engine's lock, so no other
// Engine of its state folder runs, and a socket that refuses a connection is
// what a killed one left: Open replaces it, where without Alone it is
// refused, since a busy program's socket can refuse one the same way. A
// socket that answers is refused still, and so is one an Engine of another
// state folder holds in the same folder, by go-socket's lock file beside it,
// and, on Linux and macOS, one a program is still bound to.
func Alone() Option { return func(s *start) { s.alone = true } }

// Open listens at Name in folder, an absolute path, its calls answered by
// k: the folder made private (0700) where it is not there, and refused
// where it is there and another account may enter it; the socket 0600. A
// live socket there, or a file that is not one, is refused and left as it
// is, and so is one a killed run left, unless the caller is Alone. A pipe is named for the folder, owned by this account and opened by
// it and the system alone as it is made, and a pipe already at the name is
// refused, never joined. A connection from any account but this one is closed as it is
// accepted, before a byte of it is read: the modes are not the only guard.
func Open(ctx context.Context, folder string, k Keeper, opts ...Option) (*Door, error) {
	me, err := trust.Account()
	if err != nil {
		return nil, fmt.Errorf("skein-engine's socket: the account it runs as can't be read: %w", err)
	}
	return open(ctx, folder, k, me, opts...)
}

// open is Open, trusting the connections of the account me alone, as
// go-files' trust and go-socket's peer write one (uid:<n>).
func open(ctx context.Context, folder string, k Keeper, me string, options ...Option) (*Door, error) {
	var s start
	for _, o := range options {
		o(&s)
	}
	if k == nil {
		return nil, errors.New("skein-engine's socket needs a keeper of the fleets it owns")
	}
	if !filepath.IsAbs(folder) {
		return nil, fmt.Errorf("skein-engine's socket folder %q is not an absolute path", folder)
	}
	folder = filepath.Clean(folder)
	if _, err := listen.Local(folder, Name); err != nil {
		return nil, err
	}
	root, err := trust.MkdirPrivate(folder, trust.Who{})
	if err != nil {
		return nil, fmt.Errorf("skein-engine's socket folder %s: %w", folder, err)
	}
	dir := root.Name()
	if err := root.Close(); err != nil {
		return nil, err
	}
	addr, err := listen.Local(dir, Name)
	if err != nil {
		return nil, err
	}
	// A pipe has no mode, and goes when its process does: go-socket gives it to
	// this account alone as it is made, and refuses either option for one.
	var opts []listen.ListenOption
	if !listen.IsPipe(addr) {
		opts = append(opts, listen.SocketMode(Mode))
		if s.alone {
			opts = append(opts, listen.ReplaceEvenIfBusy())
		}
	}
	setup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	l, err := listen.Listen(setup, addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("skein-engine's socket in %s: %w", dir, err)
	}
	l.Listener = peer.Listener(l.Listener, peer.Principals(me), nil)
	return &Door{l: l, k: k, c: newCommands(time.Now), in: newInside(k), calls: newCallers(time.Now), stats: newRouteStats(time.Now)}, nil
}

// Addr is the socket's path.
func (d *Door) Addr() string { return d.l.Addr().String() }

// Serve answers calls until ctx ends or a person's stop is taken, then
// closes the socket, which removes it. A call open 5 seconds past that is
// cut. Taken's do is told of a stop taken before the socket begins to close.
func (d *Door) Serve(ctx context.Context) error {
	o := listen.Options{Grace: 5 * time.Second, ReadHeaderTimeout: 10 * time.Second, KeepAlive: time.Minute}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	ends := func() {
		if d.taken != nil {
			d.taken()
		}
		stop()
	}
	err := listen.Serve(ctx, []*listen.Listener{d.l}, listen.Same(d.calls.count(serving(d.in, d.c, d.stats, ends))), o)
	return errors.Join(err, d.l.Close())
}

// Taken has do told that a person's stop was taken, before the socket begins
// to close, so whoever holds a call open at it, as a fleet's worker holds its
// wait for a Command, can be told to end and not be waited out. It is told
// again when the stop's answer was read and when the wait for that ran out.
// Call it before Serve.
func (d *Door) Taken(do func()) { d.taken = do }

// Own has own say which calls, by their headers, are this Engine's own, made
// by its own process: they are no caller's, whatever they name themselves.
// Call it before Serve.
func (d *Door) Own(own func(http.Header) bool) { d.calls.own = own }

// Asked is one caller with a call open now, by the name it gives itself, ""
// for none, and when the last call that ended did. The Engine's own calls
// are no caller's.
func (d *Door) Asked() (open string, last time.Time) { return d.calls.asked() }

// Hold has the calls that come wait until LetIn, false where one is open or
// ended since the last Asked; LetIn lets them go on, or refuses them, gone,
// as an Engine that is down.
func (d *Door) Hold() bool { return d.calls.hold() }

// LetIn ends a Hold.
func (d *Door) LetIn(gone bool) { d.calls.letIn(gone) }

// Began is told that fleet's worker is about to run: a Command that comes
// before its first ask is held for it, however long ago the one before it
// asked (spec.Workers).
func (d *Door) Began(fleet string) { d.c.given(fleet) }

// Ended is told that fleet's worker ended, why: each Command it took and did
// not answer is answered not done, since it may be partly applied, and its
// caller waits no longer. Whoever runs the workers tells it each end
// (spec.Workers).
func (d *Door) Ended(fleet, why string) { d.c.ended(fleet, why) }

// Kept is told each time fleet is owned or let go: its worker's wait for a
// Command ends, and the worker is told which.
func (d *Door) Kept(fleet string) {
	d.c.mu.Lock()
	defer d.c.mu.Unlock()
	d.c.wakes(fleet)
}

// Close closes a socket never served, removing it; Serve closes its own.
func (d *Door) Close() error { return d.l.Close() }
