package socket

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-socket/dial"
	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-socket/peer"
	"github.com/birdtable/go-testkit"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/identity/osuser"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ownGroup is this account's primary group, by name and id: the group a
// test's socket is given, since an account may give a file only to a group
// it is in.
func ownGroup(t *testing.T) (string, uint32) {
	t.Helper()
	me, err := user.Current()
	if err != nil {
		t.Fatalf("this account can't be read: %v", err)
	}
	g, err := user.LookupGroupId(me.Gid)
	if err != nil {
		g, err = machineGroup(me)
	}
	if err != nil {
		t.Fatalf("this account's group %s has no name: %v", me.Gid, err)
	}
	gid, err := strconv.ParseUint(g.Gid, 10, 32)
	if err != nil {
		// A group that is no number is named by its id, as machine.toml may.
		return g.Gid, 0
	}
	return g.Name, uint32(gid)
}

// machineGroup is a group me is in that this machine or its domain made,
// where the account's primary group is the account itself and no group: a
// group every caller is in (S-1-5-32-545, S-1-1-0) is not one a pipe lists.
func machineGroup(me *user.User) (*user.Group, error) {
	ids, err := me.GroupIds()
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if !strings.HasPrefix(id, "S-1-5-21-") && id != "S-1-5-32-544" {
			continue
		}
		if g, err := user.LookupGroupId(id); err == nil {
			return g, nil
		}
	}
	return nil, errors.New("this account is in no group of the machine's own")
}

// piped is whether the socket for state is a named pipe on this system, as
// go-socket's listen.Local says: then no folder holds it and it has no mode.
func piped(t *testing.T, state string) bool {
	t.Helper()
	addr, err := listen.Local(Dir(state), Name)
	if err != nil {
		t.Fatal(err)
	}
	return listen.IsPipe(addr)
}

// stateFolder is a state folder of the test's own, 0700 as skein's is,
// short enough for a socket's path whatever TMPDIR is, with the socket's
// folder made beside it as its caller makes it.
func stateFolder(t *testing.T) string {
	t.Helper()
	state := filepath.Join(testkit.ShortDir(t), "s")
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if piped(t, state) {
		return state
	}
	group, _ := ownGroup(t)
	if err := dirs.MkdirGroup(Dir(state), group, FolderMode); err != nil {
		t.Fatal(err)
	}
	return state
}

// listening is the socket on c, closed when the test ends.
func listening(t *testing.T, c Config) *Socket {
	t.Helper()
	s, err := Listen(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// served is the socket on c, served until the test ends.
func served(t *testing.T, c Config) *Socket {
	t.Helper()
	s, err := Listen(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	return s
}

// call is a GET on the socket at path, its status and body, or the error
// of a call refused before it was answered.
func call(ctx context.Context, path string) (int, string, error) {
	dialAt := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, path)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dialAt}, Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://socket/approvals", nil)
	if err != nil {
		return 0, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), err
}

// counted is a handler that counts its runs and answers the caller's ID.
type counted struct{ ran atomic.Int32 }

func (h *counted) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.ran.Add(1)
	who, _ := Caller(r.Context())
	_, _ = io.WriteString(w, who.ID)
}

// A call on the socket carries the caller's account, read by osuser from
// the kernel (go-socket's peer.PeerOf) before a byte of the call; a caller
// whose account can't be read is refused at accept and the handler never
// runs, so nothing is written.
//
// What it costs when this fails: a caller with no account the kernel names,
// or one a page forged, decides an approval as somebody.
func TestPeerCredRequired(t *testing.T) {
	t.Parallel()
	group, _ := ownGroup(t)

	t.Run("read", func(t *testing.T) {
		t.Parallel()
		me, err := trust.Account()
		if err != nil {
			t.Fatalf("this account can't be read: %v", err)
		}
		var got atomic.Value
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			who, _ := Caller(r.Context())
			got.Store(who)
			_, _ = io.WriteString(w, who.ID)
		})
		roles := func(string) []spec.Role { return []spec.Role{"approver"} }
		s := served(t, Config{State: stateFolder(t), Group: group, Peer: osuser.New(roles).Peer, Handler: h})
		code, body, err := call(t.Context(), s.Addr())
		if err != nil || code != http.StatusOK || body != me {
			t.Fatalf("call = %d %q, %v; want 200 %q", code, body, err, me)
		}
		if who, _ := got.Load().(spec.Principal); who.ID != me || len(who.Roles) != 1 {
			t.Errorf("the handler's caller is %+v, want %s with its roles", who, me)
		}
	})

	t.Run("unread", func(t *testing.T) {
		t.Parallel()
		h := &counted{}
		var refused atomic.Int32
		cannot := func(net.Conn) (spec.Principal, error) { return spec.Principal{}, errors.ErrUnsupported }
		s := served(t, Config{State: stateFolder(t), Group: group, Peer: cannot, Handler: h, Refused: func(error) { refused.Add(1) }})
		if code, body, err := call(t.Context(), s.Addr()); err == nil {
			t.Errorf("a caller whose account can't be read was answered %d %q", code, body)
		}
		if n := h.ran.Load(); n != 0 {
			t.Errorf("the handler ran %d times for a caller whose account can't be read", n)
		}
		if refused.Load() == 0 {
			t.Error("the refusal was told to nobody")
		}
	})

	t.Run("guard", func(t *testing.T) {
		t.Parallel()
		h := &counted{}
		w := &recorder{header: http.Header{}}
		guard(h).ServeHTTP(w, (&http.Request{}).WithContext(t.Context()))
		if w.code != http.StatusForbidden || h.ran.Load() != 0 {
			t.Errorf("a call with no caller in its context got %d and ran the handler %d times", w.code, h.ran.Load())
		}
	})
}

// recorder is an http.ResponseWriter that keeps the status.
type recorder struct {
	header http.Header
	code   int
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) Write(b []byte) (int, error) { return len(b), nil }
func (r *recorder) WriteHeader(code int)        { r.code = code }

// The socket is 0660 and the named group's, in a 0750 folder of that group beside
// the state folder; a second listener at a live socket is refused and leaves it, and
// Close removes it.
//
// What it costs when this fails: another account outside the group calls
// as an approver, or a second skein takes the owner's socket from the first.
func TestTheSocketIsTheOwnersAndTheGroupsAlone(t *testing.T) {
	t.Parallel()
	group, gid := ownGroup(t)
	state := stateFolder(t)
	peer := func(net.Conn) (spec.Principal, error) { return spec.Principal{ID: "uid:1"}, nil }
	c := Config{State: state, Group: group, Peer: peer, Handler: http.NotFoundHandler()}
	s := listening(t, c)
	if piped(t, state) {
		pipeIsTheOwnersAlone(t, s, c)
		return
	}

	dir, err := os.Lstat(Dir(state))
	if err != nil || !dir.IsDir() || dir.Mode().Perm() != FolderMode {
		t.Errorf("the socket's folder is %v, %v; want a folder %v", dir.Mode(), err, FolderMode)
	}
	if _, err := trust.Path(Dir(state), trust.Folder, trust.Who{Group: func(g uint32) bool { return g == gid }}); err != nil {
		t.Errorf("the socket's folder is not the group %s's: %v", group, err)
	}
	if rel, err := filepath.Rel(state, Dir(state)); err != nil || filepath.IsLocal(rel) {
		t.Errorf("the socket's folder %s is inside the state folder %s (%v)", Dir(state), state, err)
	}
	sock, err := os.Lstat(s.Addr())
	if err != nil || sock.Mode().Type() != fs.ModeSocket || sock.Mode().Perm() != Mode {
		t.Fatalf("the socket is %v, %v; want a socket %v", sock.Mode(), err, Mode)
	}
	if filepath.Base(s.Addr()) != Name {
		t.Errorf("the socket is at %s, want %s", s.Addr(), Name)
	}
	if _, err := trust.Path(s.Addr(), trust.Socket, trust.Who{Group: func(g uint32) bool { return g == gid }}); err != nil {
		t.Errorf("the socket is not the group %s's: %v", group, err)
	}
	if _, err := trust.Path(s.Addr(), trust.Socket, trust.Who{Group: func(g uint32) bool { return g != gid }}); err == nil {
		t.Error("the socket passed as another group's")
	}

	if again, err := Listen(t.Context(), c); err == nil {
		_ = again.Close()
		t.Error("a second listener took the live socket")
	}
	if _, err := os.Lstat(s.Addr()); err != nil {
		t.Errorf("a refused second listener moved the live socket: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if _, err := os.Lstat(s.Addr()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Close left the socket: %v", err)
	}
}

// pipeIsTheOwnersAlone holds a pipe s, listened for c, to what a socket's
// mode, group and folder give: this account owns it, a second listener at
// its name is refused and leaves it, a group no group answers to makes none,
// and Close leaves nothing serving.
func pipeIsTheOwnersAlone(t *testing.T, s *Socket, c Config) {
	t.Helper()
	if !strings.HasPrefix(s.Addr(), `\\.\pipe\`+Name+"-") {
		t.Errorf("the pipe is at %s, want %s and the folder's digits", s.Addr(), Name)
	}
	if again, err := Listen(t.Context(), c); err == nil {
		_ = again.Close()
		t.Error("a second listener took the live pipe")
	}
	nobody := c
	nobody.State = filepath.Join(c.State, "other")
	nobody.Group = "no-such-group-acme"
	if l, err := Listen(t.Context(), nobody); err == nil {
		_ = l.Close()
		t.Error("a pipe was made for a group the system does not know")
	}
	go func() {
		if conn, err := s.l.Accept(); err == nil {
			_ = conn.Close()
		}
	}()
	bound, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	conn, err := dial.Local(bound, s.Addr())
	if err != nil {
		t.Fatalf("this account's own dial: %v", err)
	}
	owner, err := peer.PeerOf(conn)
	_ = conn.Close()
	if me, meErr := trust.Account(); err != nil || meErr != nil || owner.User != me {
		t.Errorf("the pipe's owner is %q (%v), want this account %q (%v)", owner.User, err, me, meErr)
	}
	if err := s.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if conn, err := dial.Local(bound, s.Addr()); !errors.Is(err, dial.ErrNotRunning) {
		if err == nil {
			_ = conn.Close()
		}
		t.Errorf("the pipe after Close: %v, want nothing serving", err)
	}
}

// Listen refuses, before it makes anything, a config with no reader of the
// peer, no group or a relative state folder, and a socket folder another
// account may write, where the socket could be swapped under it.
func TestAnIncompleteConfigOrAnOpenFolderMakesNothing(t *testing.T) {
	t.Parallel()
	group, _ := ownGroup(t)
	state := stateFolder(t)
	ok := Config{State: state, Group: group, Peer: func(net.Conn) (spec.Principal, error) { return spec.Principal{}, nil }, Handler: http.NotFoundHandler()}
	for name, c := range map[string]Config{
		"no peer":  {State: state, Group: group, Handler: ok.Handler},
		"relative": {State: "state", Group: group, Peer: ok.Peer, Handler: ok.Handler},
		"no group": {State: state, Peer: ok.Peer, Handler: ok.Handler},
	} {
		if _, err := Listen(t.Context(), c); err == nil {
			t.Errorf("%s: listened", name)
		}
	}
	if piped(t, state) {
		return // a pipe is in no folder: there is none to open to others
	}
	if err := os.Chmod(Dir(state), 0o777); err != nil {
		t.Fatal(err)
	}
	if s, err := Listen(t.Context(), ok); err == nil {
		_ = s.Close()
		t.Error("listened in a folder every account may write")
	}
	if ents, err := os.ReadDir(Dir(state)); err != nil || len(ents) != 0 {
		t.Errorf("a refused Listen left %v in the folder (%v)", ents, err)
	}
}

// A system with neither a socket nor a pipe to give is the named error, and
// it wraps errors.ErrUnsupported, so a caller tells it from a failure.
func TestWithNoSocketAndNoPipeTheSocketIsANamedUnsupported(t *testing.T) {
	t.Parallel()
	if !errors.Is(ErrNotHere, errors.ErrUnsupported) {
		t.Error("ErrNotHere does not wrap errors.ErrUnsupported")
	}
}
