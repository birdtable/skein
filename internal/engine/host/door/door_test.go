package door

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-socket/dial"
	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-socket/peer"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// opened is a door in a folder of the test's own, short enough for a
// socket's path on every system, closed when the test ends. A system with
// no Unix socket refuses it by name, and the test ends there.
func opened(t *testing.T) (*Door, string) {
	t.Helper()
	folder := filepath.Join(testkit.ShortDir(t), Folder)
	d, err := Open(t.Context(), folder, &keeper{})
	if errors.Is(err, ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d, folder
}

// up asks the socket at addr "are you up".
func up(ctx context.Context, addr string) (spec.EngineUp, int, error) {
	dialAt := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, addr)
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dialAt}, Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://engine"+UpPath, nil)
	if err != nil {
		return spec.EngineUp{}, 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return spec.EngineUp{}, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	var got spec.EngineUp
	if resp.StatusCode == http.StatusOK {
		err = json.NewDecoder(resp.Body).Decode(&got)
	}
	return got, resp.StatusCode, err
}

// The door makes its folder 0700 and its socket 0600, or a pipe named for
// the folder where go-socket gives one, answers "are you up" with the
// contract version and nothing else, and once its context ends it stops,
// the socket gone from the folder and nothing serving at the address.
//
// What it costs when this fails: another account on the machine reaches
// the engine, a caller reads a version the hooks and the brief do not
// speak, or a stopped engine leaves a socket that refuses the next start.
func TestTheDoorAnswersAreYouUpAndStopsCleanly(t *testing.T) {
	t.Parallel()
	d, folder := opened(t)
	modes := map[string]fs.FileMode{folder: FolderMode, d.Addr(): Mode}
	if listen.IsPipe(d.Addr()) {
		// A pipe is no file and has no mode: its name and its owner are read.
		modes = nil
		if want, err := listen.Local(folder, Name); err != nil || !strings.HasPrefix(d.Addr(), `\\.\pipe\`+Name+"-") || len(d.Addr()) != len(want) {
			t.Errorf("the pipe's name: %s, want one as %s (%v)", d.Addr(), want, err)
		}
	} else if filepath.Base(d.Addr()) != Name {
		t.Errorf("the socket's path: %s", d.Addr())
	}
	for path, want := range modes {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != want {
			t.Errorf("%s is %o, want %o", path, fi.Mode().Perm(), want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()

	if listen.IsPipe(d.Addr()) {
		bound, stop := context.WithTimeout(t.Context(), 10*time.Second)
		c, err := dial.Local(bound, d.Addr())
		stop()
		if err != nil {
			t.Fatal(err)
		}
		owner, err := peer.PeerOf(c)
		_ = c.Close()
		if me, meErr := trust.Account(); err != nil || meErr != nil || owner.User != me {
			t.Errorf("the pipe's owner is %q (%v), want this account %q (%v)", owner.User, err, me, meErr)
		}
	}
	got, code, err := up(t.Context(), d.Addr())
	if err != nil || code != http.StatusOK || got.Contract != spec.DoorVersion {
		t.Errorf("are you up: %+v %d %v, want contract %d", got, code, err, spec.DoorVersion)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://engine"+UpPath, nil)
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, d.Addr())
	}}, Timeout: 10 * time.Second}
	if resp, err := client.Do(req); err != nil || resp.StatusCode == http.StatusOK {
		t.Errorf("a POST was answered: %v %v", resp, err)
	} else {
		_ = resp.Body.Close()
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the stop: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the door did not stop within 10 s of its context ending")
	}
	after, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	if c, err := dial.Local(after, d.Addr()); !errors.Is(err, dial.ErrNotRunning) {
		if err == nil {
			_ = c.Close()
		}
		t.Errorf("the address after the stop: %v, want nothing serving", err)
	}
	if listen.IsPipe(d.Addr()) {
		return
	}
	if _, err := os.Lstat(d.Addr()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket is still there after the stop: %v", err)
	}
}

// A second door at a live one's socket is refused, and the first still
// answers.
//
// What it costs when this fails: a second engine takes the first one's
// socket, and callers reach whichever bound last.
func TestASecondDoorAtALiveSocketIsRefused(t *testing.T) {
	t.Parallel()
	d, folder := opened(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { _ = d.Serve(ctx) }()
	if second, err := Open(t.Context(), folder, &keeper{}); err == nil {
		_ = second.Close()
		t.Fatal("a second door opened at a live socket")
	}
	if got, _, err := up(t.Context(), d.Addr()); err != nil || got.Contract != spec.DoorVersion {
		t.Errorf("the first door after the refusal: %+v %v", got, err)
	}
}

// A folder another account may enter is refused and left as it is, and so
// is a folder named by a relative path. Where the door is a pipe no folder
// holds it, so only the relative path and the missing keeper are refused.
//
// What it costs when this fails: the engine listens where another account
// on the machine can reach or replace its socket.
func TestAFolderOthersMayEnterIsRefused(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(testkit.ShortDir(t), Folder)
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if addr, err := listen.Local(folder, Name); err != nil {
		t.Fatal(err)
	} else if !listen.IsPipe(addr) {
		d, err := Open(t.Context(), folder, &keeper{})
		if err == nil {
			_ = d.Close()
			t.Fatal("a door opened in a folder others may enter")
		}
		if fi, err := os.Stat(folder); err != nil || fi.Mode().Perm() != 0o755 {
			t.Errorf("the folder was changed: %v %v", fi, err)
		}
		if _, err := os.Lstat(filepath.Join(folder, Name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a socket was made in it: %v", err)
		}
	}
	if _, err := Open(t.Context(), filepath.Join("relative", Folder), &keeper{}); err == nil {
		t.Error("a relative folder was taken")
	}
	if _, err := Open(t.Context(), folder, nil); err == nil {
		t.Error("a door with no keeper was opened")
	}
}

// A door that trusts another account closes this one's connection as it is
// accepted: the request gets no answer, and neither the parser nor the
// keeper sees a byte of it. The same request to a door that trusts this
// account is answered, and reaches the keeper.
//
// What it costs when this fails: another account on the machine reaches the
// engine through a socket whose modes went wrong, or through a folder it
// was let into, and owns or lets go a person's fleets.
func TestAnotherAccountsConnectionIsClosedBeforeAByteIsRead(t *testing.T) {
	t.Parallel()
	me, err := trust.Account()
	if err != nil {
		t.Fatal(err)
	}
	// Another account as this system writes one: the next uid, or, where an
	// account is no uid, a made-up SID no account holds.
	other := "S-1-5-21-1-2-3-1001"
	if uid, ok := (peer.Peer{User: me}).UID(); ok {
		other = peer.Unix(uid + 1)
	}
	file, err := filepath.Abs(filepath.Join(string(filepath.Separator), "w", "acme", "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	asked, err := json.Marshal(map[string]any{"contract": spec.DoorVersion, "name": "acme", "file": file})
	if err != nil {
		t.Fatal(err)
	}
	own := string(asked)
	for _, tc := range []struct {
		who     string
		trusted string
		answers bool
	}{
		{"another account", other, false},
		{"this account", me, true},
	} {
		k := &keeper{}
		d, err := open(t.Context(), filepath.Join(testkit.ShortDir(t), Folder), k, tc.trusted)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- d.Serve(ctx) }()
		client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial.Local(ctx, d.Addr())
		}}, Timeout: 10 * time.Second}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://engine"+OwnPath, strings.NewReader(own))
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		if answered := err == nil && resp.StatusCode == http.StatusOK; answered != tc.answers || (k.calls > 0) != tc.answers {
			t.Errorf("a door trusting %s: answered %v (%v), the keeper reached %d times; want answered %v", tc.who, answered, err, k.calls, tc.answers)
		}
		cancel()
		if err := <-done; err != nil {
			t.Errorf("a door trusting %s, its stop: %v", tc.who, err)
		}
	}
}
