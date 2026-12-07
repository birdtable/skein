// Package door is skein-engine's socket: a Unix socket in a folder only its
// owner may enter, which answers "are you up" with the contract the engine
// speaks, spec.ContractVersion. go-files' trust makes the folder private, or
// refuses one that is not, and go-socket's listen makes the socket in it.
// This package holds where the socket is, its modes and what it answers.
package door

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-socket/listen"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The socket's place, modes and the one call it answers. A socket's path is
// held to about 104 bytes on macOS and 108 on Linux, so the folder is short:
// Dir of the state folder.
const (
	Folder     = "engine"
	Name       = "engine.sock"
	FolderMode = fs.FileMode(0o700)
	Mode       = fs.FileMode(0o600)
	UpPath     = "/up"
)

// ErrNotHere is the socket asked of a system with no Unix socket, Windows.
var ErrNotHere = fmt.Errorf("skein-engine's socket is a Unix socket, which this system does not have: %w", errors.ErrUnsupported)

// Dir is the socket's folder under the state folder state.
func Dir(state string) string { return filepath.Join(state, Folder) }

// A Door is the listening socket.
type Door struct {
	l *listen.Listener
}

// Open listens at Name in folder, an absolute path: the folder made private
// (0700) where it is not there, and refused where it is there and another
// account may enter it; the socket 0600. A live socket there, or a file that
// is not one, is refused and left as it is.
func Open(ctx context.Context, folder string) (*Door, error) {
	if !filepath.IsAbs(folder) {
		return nil, fmt.Errorf("skein-engine's socket folder %q is not an absolute path", folder)
	}
	folder = filepath.Clean(folder)
	addr, err := listen.Local(folder, Name)
	if err != nil {
		return nil, err
	}
	if isPipe(addr) {
		return nil, ErrNotHere
	}
	root, err := trust.MkdirPrivate(folder, trust.Who{})
	if err != nil {
		return nil, fmt.Errorf("skein-engine's socket folder %s: %w", folder, err)
	}
	dir := root.Name()
	if err := root.Close(); err != nil {
		return nil, err
	}
	if addr, err = listen.Local(dir, Name); err != nil {
		return nil, err
	}
	setup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	l, err := listen.Listen(setup, addr, listen.SocketMode(Mode))
	if err != nil {
		return nil, fmt.Errorf("skein-engine's socket in %s: %w", dir, err)
	}
	return &Door{l: l}, nil
}

// isPipe is whether addr, as listen.Local gives it, is a named pipe's:
// Windows', where a Unix socket's path is on every other system.
func isPipe(addr string) bool { return strings.HasPrefix(addr, `\\.\pipe\`) }

// Addr is the socket's path.
func (d *Door) Addr() string { return d.l.Addr().String() }

// Serve answers calls until ctx ends, then closes the socket, which removes
// it. A call open 5 seconds past ctx's end is cut.
func (d *Door) Serve(ctx context.Context) error {
	o := listen.Options{Grace: 5 * time.Second, ReadHeaderTimeout: 10 * time.Second, KeepAlive: time.Minute}
	err := listen.Serve(ctx, []*listen.Listener{d.l}, listen.Same(Handler()), o)
	return errors.Join(err, d.l.Close())
}

// Close closes a socket never served, removing it; Serve closes its own.
func (d *Door) Close() error { return d.l.Close() }

// Handler answers GET UpPath with spec.EngineUp, as JSON, and refuses
// every other call.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+UpPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(spec.EngineUp{Contract: spec.ContractVersion}) //nolint:errcheck // the status is sent; a write that fails has no one left to tell
	})
	return mux
}
