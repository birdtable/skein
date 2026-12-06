package view

import (
	"context"
	"strings"
	"testing"
)

// The view never listens beyond the machine: every address that is not
// loopback is refused, names included, since a name can resolve to anything,
// and Listen refuses each with CheckAddr's own words before anything is bound.
// localhost is the one name taken, and only while it resolves to loopback.
func TestTheViewListensOnLoopbackOnly(t *testing.T) {
	hosts(t, "127.0.0.1", "::1")
	for _, ok := range []string{"127.0.0.1:7420", "[::1]:7420", "127.0.0.2:80", "localhost:7420", "LOCALHOST.:7420"} {
		if err := CheckAddr(ok); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:7420", ":7420", "[::]:7420", "192.0.2.1:7420", "198.51.100.7:7420", "[fe80::1]:7420", "::1:7420", "box.example.com:7420", "localhost.example.com:7420", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:http"} {
		want := CheckAddr(bad)
		if want == nil {
			t.Errorf("%s was let through", bad)
			continue
		}
		if l, err := Listen(t.Context(), bad); err == nil || err.Error() != want.Error() {
			if l != nil {
				_ = l.Close()
			}
			t.Errorf("Listen on %s: %v, want %v", bad, err, want)
		}
	}
}

// hosts makes localhost resolve to ips for the test.
func hosts(t *testing.T, ips ...string) {
	t.Helper()
	was := LookupHost
	t.Cleanup(func() { LookupHost = was })
	LookupHost = func(context.Context, string) ([]string, error) { return ips, nil }
}

// localhost is listened on as the loopback IP it resolves to, 127.0.0.1
// first, so what is listened on is what was checked; a hosts file that
// points it beyond the machine is refused, and ::1 without brackets is told
// how to write it (the live matrix's N-08).
//
// What it costs when this fails: `skein view --addr localhost:7420` is
// refused as "not loopback", or a localhost that a hosts file sends to the
// LAN is listened on.
func TestLocalhostIsTakenOnlyAsLoopback(t *testing.T) {
	for _, c := range []struct {
		ips  []string
		want string
	}{
		{[]string{"::1", "127.0.0.1"}, "127.0.0.1:7420"},
		{[]string{"::1"}, "[::1]:7420"},
	} {
		hosts(t, c.ips...)
		if got, err := ListenAddr("localhost:7420"); err != nil || got != c.want {
			t.Errorf("localhost as %v: %q %v, want %q", c.ips, got, err, c.want)
		}
	}
	hosts(t, "127.0.0.1", "192.0.2.7")
	if _, err := ListenAddr("localhost:7420"); err == nil || !strings.Contains(err.Error(), "resolves to 192.0.2.7 here, which is not loopback") {
		t.Errorf("a localhost beyond the machine: %v", err)
	}
	hosts(t)
	if _, err := ListenAddr("localhost:7420"); err == nil {
		t.Error("a localhost that resolves to nothing was taken")
	}
	if _, err := ListenAddr("::1:7420"); err == nil || !strings.Contains(err.Error(), "[::1]:7420") {
		t.Errorf("::1 without brackets: %v", err)
	}
	if got, err := ListenAddr("[::1]:7420"); err != nil || got != "[::1]:7420" {
		t.Errorf("[::1]: %q %v", got, err)
	}
}
