package engineclient

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// listening is a Unix socket at a short path of the test's own, closed
// when the test ends. A system with no Unix socket ends the test there.
func listening(t *testing.T, addr string) *net.UnixListener {
	t.Helper()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: addr, Net: "unix"})
	if err != nil {
		t.Skip("no Unix socket could be made here: " + err.Error()) //nolint:forbidigo // tests.admission.5: Windows may have no Unix socket; the refusal is what it gives
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// address is where an Engine whose sockets are in folder listens, as
// go-socket names it on this system.
func address(t *testing.T, folder string) string {
	t.Helper()
	addr, err := listen.Local(folder, spec.EngineSocketName)
	if err != nil {
		t.Fatal(err)
	}
	return addr
}

// answering is a listener at address(folder), as the Engine's door is made,
// closed when the test ends.
func answering(t *testing.T, folder string) (string, net.Listener) {
	t.Helper()
	addr := address(t, folder)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	l, err := listen.Listen(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return addr, l
}

// notRunning holds err to ErrNotRunning.
func notRunning(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, ErrNotRunning) {
		t.Errorf("%s: %v, want not running", what, err)
	}
}

// Nothing at the address is not running.
//
// What it costs when this fails: a person's command on a machine where the
// Engine never ran says it could not read the Engine, not that it is down.
func TestNoFileIsNotRunning(t *testing.T) {
	t.Parallel()
	_, err := Dial{}.Local(t.Context(), address(t, testkit.ShortDir(t)))
	notRunning(t, "nothing there", err)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("nothing there: %v, want its not-exist kept", err)
	}
}

// A socket nothing listens on, its file left behind, refuses the call:
// not running.
//
// What it costs when this fails: an Engine that stopped and left its
// socket is read as one that answers wrongly, and its unit is not started.
func TestARefusedConnectionIsNotRunning(t *testing.T) {
	t.Parallel()
	addr := filepath.Join(testkit.ShortDir(t), "engine.sock")
	l := listening(t, addr)
	l.SetUnlinkOnClose(false)
	_ = l.Close()
	if _, err := os.Lstat(addr); err != nil {
		t.Fatalf("the socket's file went with its listener: %v", err)
	}
	_, err := Dial{}.Local(t.Context(), addr)
	notRunning(t, "a refused connection", err)
}

// A socket in a folder the caller may not enter is a permission refused,
// never not running.
//
// What it costs when this fails: a command started as another account
// starts the Engine's unit again over one that runs.
func TestAPermissionRefusedIsNotNotRunning(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(testkit.ShortDir(t), "shut")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	addr := filepath.Join(folder, "engine.sock")
	listening(t, addr)
	if err := os.Chmod(folder, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	if _, err := os.ReadDir(folder); err == nil {
		t.Skip("this account enters a folder of mode 0, so no permission is refused here") //nolint:forbidigo // tests.admission.5: root and Windows enter it; there is nothing to refuse
	}
	_, err := Dial{}.Local(t.Context(), addr)
	if !errors.Is(err, fs.ErrPermission) || errors.Is(err, ErrNotRunning) {
		t.Errorf("a permission refused: %v, want fs.ErrPermission and not not-running", err)
	}
}

// A context that ended is its own error, never not running, and Until
// stops on it at once.
//
// What it costs when this fails: a person's Ctrl-C reads as an Engine that
// is down, and its unit is started.
func TestTheContextsOwnErrorIsNotNotRunning(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	addr := filepath.Join(testkit.ShortDir(t), "engine.sock")
	for what, dial := range map[string]func() error{
		"Local": func() error { _, err := Dial{}.Local(ctx, addr); return err },
		"Until": func() error { _, err := Dial{}.Until(ctx, addr, time.Now().Add(time.Minute)); return err },
	} {
		if err := dial(); !errors.Is(err, context.Canceled) || errors.Is(err, ErrNotRunning) {
			t.Errorf("%s with its context ended: %v, want context.Canceled and not not-running", what, err)
		}
	}
}

// The port's looseness, named: a failed dial that is neither a permission
// refused nor the context's end is not running, whatever the system said.
// A path too long for a socket's address is one such dial.
//
// What it costs when this fails: nothing yet; it fails the day a dial that
// names a connection refused tightens the port, and this test goes then.
func TestAnyOtherFailedDialIsNotRunning(t *testing.T) {
	t.Parallel()
	addr := filepath.Join(testkit.ShortDir(t), strings.Repeat("x", 200))
	_, err := Dial{}.Local(t.Context(), addr)
	notRunning(t, "a path too long for a socket", err)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		t.Errorf("a path too long for a socket: %v, which is not the other kind of failed dial", err)
	}
}

// Until dials again while nothing listens and takes the call once the
// socket does, and with none by its deadline answers not running.
//
// What it costs when this fails: a person's command gives up on an Engine
// its unit has just started, or waits past its deadline.
func TestUntilDialsUntilTheSocketListens(t *testing.T) {
	t.Parallel()
	addr := filepath.Join(testkit.ShortDir(t), "engine.sock")
	if _, err := (Dial{}).Until(t.Context(), addr, time.Now().Add(3*poll)); !errors.Is(err, ErrNotRunning) {
		t.Errorf("nothing listening by the deadline: %v, want not running", err)
	}
	dials := 0
	local := func(context.Context, string) (net.Conn, error) {
		if dials++; dials < 3 {
			return nil, ErrNotRunning
		}
		c, _ := net.Pipe()
		return c, nil
	}
	c, err := until(t.Context(), addr, time.Now().Add(time.Minute), local)
	if err != nil || dials != 3 {
		t.Fatalf("a socket that listens on the third dial: %v after %d dials", err, dials)
	}
	_ = c.Close()
}

// fakeDial answers each dial with err.
type fakeDial struct{ err error }

func (f fakeDial) Local(context.Context, string) (net.Conn, error) { return nil, f.err }
func (f fakeDial) Until(context.Context, string, time.Time) (net.Conn, error) {
	return nil, f.err
}

// The client is down only where its dial is not running: a permission
// refused and the context's end come back as they are, naming the socket.
//
// What it costs when this fails: the command starts the Engine's unit for
// a socket it may not reach, or for a Ctrl-C.
func TestTheClientIsDownOnlyWhereNothingListens(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		err  error
		down bool
	}{
		{"not running", ErrNotRunning, true},
		{"permission", fs.ErrPermission, false},
		{"context", context.Canceled, false},
	} {
		cl := New("/box/engine.sock", fakeDial{err: c.err})
		for what, err := range map[string]error{"up": cl.Up(t.Context()), "await": cl.Await(t.Context(), time.Now())} {
			if errors.Is(err, spec.ErrEngineDown) != c.down || !errors.Is(err, c.err) && !c.down || !strings.Contains(err.Error(), "/box/engine.sock") {
				t.Errorf("%s, %s: %v, want down %v", c.name, what, err, c.down)
			}
		}
	}
}
