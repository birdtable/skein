// Package view serves the read-only live view of the formation. It listens
// on the loopback address only. A phone reaches it
// through `tailscale serve`, which keeps it on the tailnet; skein itself
// never listens on another address.
package view

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-socket/listen"
)

// DefaultAddr is where the view listens unless told otherwise.
const DefaultAddr = "127.0.0.1:7420"

// CheckAddr refuses any address that is not loopback: 0.0.0.0, ::, a LAN or
// tailnet address, or a name, which could resolve to any of them; localhost
// is the one name, and only while every address it resolves to is loopback.
func CheckAddr(addr string) error {
	_, err := ListenAddr(addr)
	return err
}

// LookupHost resolves localhost for ListenAddr, a variable so the tests
// can hand it a hosts file that points it elsewhere.
var LookupHost = net.DefaultResolver.LookupHost

// ListenAddr is addr as the view listens on it, an IP and a port: a loopback
// IP as given, or localhost resolved, so what is listened on is the address
// that was checked and not a second lookup.
func ListenAddr(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		if ip := net.ParseIP(addr); ip != nil && ip.To4() == nil {
			return "", fmt.Errorf("%q is not host:port: an IPv6 address goes in brackets, such as [::1]:7420", addr)
		}
		return "", fmt.Errorf("%q is not host:port: %w", addr, err)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("%q has no port skein can listen on", addr)
	}
	notLoopback := fmt.Errorf("the view listens on loopback only, such as %s, and %s is not loopback. For a phone, run tailscale serve in front of it", DefaultAddr, host)
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		ips, err := LookupHost(ctx, "localhost")
		if err != nil {
			return "", fmt.Errorf("localhost does not resolve here, so give 127.0.0.1:%s: %w", port, err)
		}
		if len(ips) == 0 {
			return "", fmt.Errorf("localhost resolves to nothing here: give 127.0.0.1:%s", port)
		}
		chosen := ""
		for _, s := range ips {
			ip := net.ParseIP(s)
			if ip == nil || !ip.IsLoopback() {
				return "", fmt.Errorf("localhost resolves to %s here, which is not loopback: give 127.0.0.1:%s", s, port)
			}
			if chosen == "" || ip.To4() != nil && net.ParseIP(chosen).To4() == nil {
				chosen = ip.String() // 127.0.0.1 before ::1, as most browsers try it
			}
		}
		return net.JoinHostPort(chosen, port), nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", notLoopback
	}
	return net.JoinHostPort(ip.String(), port), nil
}

// readOnly turns away everything but GET and HEAD: the view changes nothing,
// so it accepts nothing that could ask it to.
func readOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "the view is read-only", http.StatusMethodNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Serve listens on addr, which CheckAddr must pass, until ctx ends: Listen
// binds it, and serve answers on it. With ls, which Activated gave, it
// serves those instead, until ctx ends or it has been idle for Idle.
func Serve(ctx context.Context, addr string, ls []*listen.Listener, h http.Handler) error {
	if ls != nil {
		return serveActivated(ctx, ls, h)
	}
	l, err := Listen(ctx, addr)
	if err != nil {
		return err
	}
	defer l.Close() //nolint:errcheck // a listener serve has stopped with: a close loses nothing
	return serve(ctx, []*listen.Listener{l}, h, nil)
}

// Listen binds addr, refused with ListenAddr's own words unless it is
// loopback, before anything is bound.
func Listen(ctx context.Context, addr string) (*listen.Listener, error) {
	addr, err := ListenAddr(addr) //nolint:contextcheck // ListenAddr makes its own context for its localhost lookup, 2 s long, as CheckAddr has none to give
	if err != nil {
		return nil, err
	}
	return bind(ctx, addr)
}

// bind is Listen once addr is checked: go-socket's listen binds it loopback
// only, within 2 s.
func bind(ctx context.Context, addr string) (*listen.Listener, error) {
	setup, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return listen.Listen(setup, addr, listen.LoopbackOnly())
}

// SocketName is the key of launchd's Sockets the view's unit listens under.
const SocketName = "view"

// Idle is how long a view launchd started stays with nothing asked of it,
// and Linger how long a connection still open then, with no request in it,
// keeps it. An open page holds it by its event stream.
const (
	Idle   = 10 * time.Minute
	Linger = 5 * time.Second
)

// Handed is the listeners launchd handed a view it started on its socket,
// named here so a caller passes them on without go-socket of its own.
type Handed = []*listen.Listener

// Activated is the view's listeners when launchd started it on its socket,
// and nil when it did not, as from a person's skein view.
func Activated() (Handed, error) {
	ls, err := listen.Activated(SocketName)
	if errors.Is(err, listen.ErrNotActivated) {
		return nil, nil
	}
	return ls, err
}

// serveActivated serves on ls until ctx ends or the view has been idle for
// Idle: launchd starts it again on the next request.
func serveActivated(ctx context.Context, ls []*listen.Listener, h http.Handler) error {
	defer func() {
		for _, l := range ls {
			l.Close() //nolint:errcheck,gosec // a listener serve has stopped with: a close loses nothing
		}
	}()
	return serve(ctx, ls, h, listen.NewIdle(Idle, Linger))
}

// serve answers h on ls. No WriteTimeout: /api/v1/events is a stream; every
// other answer has the guard's time limit. The rest bound what a slow or
// hostile client holds.
func serve(ctx context.Context, ls []*listen.Listener, h http.Handler, idle *listen.Idle) error {
	return listen.Serve(ctx, ls, listen.Same(h), listen.Options{
		Idle: idle, Grace: 5 * time.Second, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		KeepAlive: 60 * time.Second, MaxHeaderBytes: 16 << 10,
	})
}
