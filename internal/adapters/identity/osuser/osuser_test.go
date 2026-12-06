package osuser

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-socket/peer"
	"github.com/birdtable/skein/internal/domain/roster/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// me is this process's OS account, as go-files' trust reads it.
func me(t *testing.T) string {
	t.Helper()
	acct, err := trust.Account()
	if err != nil || acct == "" {
		t.Fatalf("this account: %q, %v", acct, err)
	}
	return acct
}

// Current is the OS account this process runs as; with no table it holds
// person, and with one that names it, the table's roles.
//
// What it costs when this fails: every user holds a role the project gave
// one, or none, and a record names an account that is not the user's.
func TestRoles(t *testing.T) {
	t.Parallel()
	acct := me(t)
	bare := New(contract.RoleTable(nil).For).Current()
	if bare.ID != acct {
		t.Errorf("Current is %q, not this account %q", bare.ID, acct)
	}
	if !slices.Equal(bare.Roles, []spec.Role{contract.RolePerson}) {
		t.Errorf("with no table: %v, want person", bare.Roles)
	}
	mapped := New(contract.RoleTable{acct: {"hub", "lead"}, "uid:4242": {"auditor"}}.For)
	p := mapped.Current()
	if !slices.Equal(p.Roles, []spec.Role{"hub", "lead"}) || !slices.Equal(mapped.Roles(p), []spec.Role{"hub", "lead"}) {
		t.Errorf("with a table that names %s: %v and %v, want hub, lead", acct, p.Roles, mapped.Roles(p))
	}
	if rs := mapped.Roles(spec.Principal{ID: "uid:4242"}); !slices.Equal(rs, []spec.Role{"auditor"}) {
		t.Errorf("another account the table names: %v, want auditor", rs)
	}
	other := New(contract.RoleTable{"uid:4242": {"hub"}}.For).Current()
	if !slices.Equal(other.Roles, []spec.Role{contract.RolePerson}) {
		t.Errorf("with a table that names another account: %v, want person", other.Roles)
	}
	for _, nobody := range []string{"", "-1", "uid:-1", "builder"} {
		if rs := mapped.Roles(spec.Principal{ID: nobody}); rs != nil {
			t.Errorf("%q holds %v", nobody, rs)
		}
	}
}

// pair is a connected pair of conns over a unix socket: the listener's
// end, then the dialler's.
func pair(t *testing.T, network string) (srv, cli net.Conn) {
	t.Helper()
	addr := "127.0.0.1:0"
	if network == "unix" {
		dir, err := os.MkdirTemp("/tmp", "osu") // short, whatever TMPDIR is: a socket's path has a cap of about 100 bytes, and testkit's TMPDIR is a long one
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		addr = filepath.Join(dir, "s")
	}
	ctx := context.Background()
	l, err := (&net.ListenConfig{}).Listen(ctx, network, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	cli, err = (&net.Dialer{}).DialContext(ctx, network, l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	srv, err = l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close(); _ = srv.Close() })
	_ = srv.SetReadDeadline(time.Now().Add(5 * time.Second)) // a Peer that reads the body ends here, never hangs
	return srv, cli
}

// A call on a local socket is the account the kernel recorded for its
// peer, whatever its body says, and Peer reads none of the body; a
// connection whose peer can't be named, a TCP one on loopback, is refused
// with peer's named error and is never answered as the current user.
//
// What it costs when this fails: a caller writes another's name and is
// taken for them, or a call nobody can name is recorded as this user's.
func TestPeerPrincipal(t *testing.T) {
	t.Parallel()
	o := New(contract.RoleTable(nil).For)
	const forged = "uid:0 root\n"
	srv, cli := pair(t, "unix")
	if _, onUnix := (peer.Peer{User: me(t)}).UID(); onUnix {
		if _, err := cli.Write([]byte(forged)); err != nil {
			t.Fatal(err)
		}
		p, err := o.Peer(srv)
		if err != nil || p.ID != me(t) {
			t.Errorf("the peer is %+v, %v; want this user's account %s", p, err, me(t))
		}
		if line, err := bufio.NewReader(srv).ReadString('\n'); err != nil || line != forged {
			t.Errorf("Peer read the body: what is left is %q, %v", line, err)
		}
	} else if _, err := o.Peer(srv); !errors.Is(err, peer.ErrCannotSay) {
		// a Windows account: its peer is a pipe's, and a unix socket's is refused by name
		t.Errorf("a unix socket's peer on Windows: %v, want peer.ErrCannotSay", err)
	}
	tcp, _ := pair(t, "tcp")
	p, err := o.Peer(tcp)
	if !errors.Is(err, peer.ErrCannotSay) || !errors.Is(err, errors.ErrUnsupported) || p.ID != "" || p.Roles != nil {
		t.Errorf("a TCP peer is %+v, %v; want peer.ErrCannotSay and nobody", p, err)
	}
}

// The account is a non-empty string on every system and never -1: a
// Unix uid as uid:<n>, a Windows account as its SID, as go-files' trust
// gives them, and anything else, -1, uid:-1, empty or unread, is nobody;
// this machine's own account is one of the first two.
//
// What it costs when this fails: on Windows every account reads as -1, so
// a check of it passes for anyone.
func TestTheAccountIsNeverMinusOne(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		acct string
		err  error
		want string
	}{
		{"uid:501", nil, "uid:501"},
		{"uid:0", nil, "uid:0"},
		{"S-1-5-21-3623811015-3361044348-30300820-1013", nil, "S-1-5-21-3623811015-3361044348-30300820-1013"},
		{"-1", nil, ""},
		{"uid:-1", nil, ""},
		{"uid:0501", nil, ""},
		{"S-1-", nil, ""},
		{"", nil, ""},
		{"uid:501", errors.New("unread"), ""},
	} {
		o := New(contract.RoleTable(nil).For)
		o.me = func() (string, error) { return c.acct, c.err }
		if got := o.Current().ID; got != c.want {
			t.Errorf("account %q (%v): Current is %q, want %q", c.acct, c.err, got, c.want)
		}
	}
	got := New(contract.RoleTable(nil).For).Current().ID
	if got == "" || got == "-1" || got == "uid:-1" {
		t.Errorf("this machine's account is %q", got)
	}
}
