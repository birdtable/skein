package view

// What stands between a request and the routes: the Host it names and the
// security headers every answer carries (github.com/unrolled/secure), a limit
// on how many run at once (chi's Throttle) and on how long each may take
// (http.TimeoutHandler), and chi's Recoverer, which answers a panic with a
// 500 and logs it through the view's log. A request the view refuses
// costs it nothing it would have read.

import (
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/unrolled/secure"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/kernel/logx"
	"github.com/birdtable/skein/internal/surfaces/view/web"
)

// The limits a request runs under.
const (
	// RequestTimeout is the longest one answer may take to build. The
	// readers stop at their context's end, and an answer that is still not
	// done is a 503.
	RequestTimeout = 15 * time.Second
	// MaxInFlight is how many answers are built at once; one more waits for
	// none and is a 503 with Retry-After, so a page polling hard cannot pile up readers.
	MaxInFlight = 16
	// MaxStreams is how many /api/v1/events streams are open at once.
	MaxStreams = 32
)

// Guard is the view's front door.
type Guard struct {
	// Hosts are the names the view answers to beyond loopback's, from
	// machine.toml's [view] hosts.
	Hosts []string
	Log   *slog.Logger
	// Timeout, InFlight and Streams are the limits; zero is the default.
	Timeout           time.Duration
	InFlight, Streams int
}

// Wrap is next behind the guard: chi's Recoverer outermost, then the Host
// check and the headers, then chi's Throttle, one for answers and one for
// /api/v1/events streams, each refusing at once with a 503 and Retry-After when
// full (no backlog), and the standard library's TimeoutHandler around the
// answers, outside their throttle. The page and its files, everything outside
// /api/, are the binary's own bytes and read nothing, so they pass neither: a
// page whose answers are at the limit still loads, where a refused document
// was a page with no page in it (#4706).
func (g Guard) Wrap(next http.Handler) http.Handler {
	if g.Log == nil {
		g.Log = logx.Discard()
	}
	if g.Timeout <= 0 {
		g.Timeout = RequestTimeout
	}
	if g.InFlight <= 0 {
		g.InFlight = MaxInFlight
	}
	if g.Streams <= 0 {
		g.Streams = MaxStreams
	}
	// A stream lives as long as the page: it has its own limit and no time
	// limit, and ends with the request's context.
	streams := throttle(g.Streams)(next)
	timed := http.TimeoutHandler(throttle(g.InFlight)(next), g.Timeout, errorJSON("the view took longer than "+g.Timeout.String()+" to answer"))
	answers := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// TimeoutHandler's own 503 is the Error above, and keeps the
		// headers set here; an answer in time sets its own.
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		timed.ServeHTTP(w, r)
	})
	limited := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == api.RouteEvents:
			streams.ServeHTTP(w, r)
		case r.URL.Path == api.Prefix || strings.HasPrefix(r.URL.Path, "/api/"):
			answers.ServeHTTP(w, r)
		default:
			next.ServeHTTP(w, r)
		}
	})
	recovered := middleware.Recoverer(g.headers().Handler(limited))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recovered.ServeHTTP(w, middleware.WithLogEntry(r, panicLog{g.Log, r.URL.Path}))
	})
}

// throttle is chi's Throttle at limit with no backlog: one request more is
// a 503 at once, with Retry-After: 1, so a page polling hard cannot pile up
// readers.
func throttle(limit int) func(http.Handler) http.Handler {
	return middleware.ThrottleWithOpts(middleware.ThrottleOpts{
		Limit:        limit,
		StatusCode:   http.StatusServiceUnavailable,
		RetryAfterFn: func(bool) time.Duration { return time.Second },
	})
}

// panicLog is the LogEntry chi's Recoverer tells of a panic, so it goes to
// the view's own log, redacted, and never to stderr whole.
type panicLog struct {
	log  *slog.Logger
	path string
}

// Write logs nothing: the view logs no request that did not fail.
func (p panicLog) Write(int, int, http.Header, time.Duration, any) {}

// Panic logs a request's panic and its stack, redacted by the view's log.
func (p panicLog) Panic(v any, stack []byte) {
	p.log.Error("the view failed on a request", "path", p.path, "panic", fmt.Sprint(v), "stack", string(stack))
}

// hostPatterns are the Hosts the view answers to, as unrolled/secure
// matches them: each a whole Host, port and all, case-sensitively, so each
// pattern takes any case, one trailing dot and a port itself. That is DNS
// rebinding's defence: a page on another site that resolves its own name to
// 127.0.0.1 still sends its own name.
//
// A *.ts.net name is the one tailscale serve forwards, with the client's
// Host as it is (tailscale/ipn/ipnlocal/serve.go, r.Out.Host = r.In.Host).
// Only Tailscale answers for that zone, so no remote page can point such a
// name at 127.0.0.1; the X-Forwarded-Host skein once asked for beside it
// stopped no rebinding page, whose own fetch can set it. The label
// pattern names its characters and never .*, so a Host holding @, /, \ or a
// space matches nothing.
func hostPatterns(names []string) []string {
	const tail = `\.?(:\d+)?`
	out := []string{
		`(?i)localhost` + tail,
		`127\.\d{1,3}\.\d{1,3}\.\d{1,3}(:\d+)?`,
		`\[::1\](:\d+)?`,
		`(?i)[a-z0-9-]+(\.[a-z0-9-]+)*\.ts\.net` + tail,
	}
	for _, n := range names {
		if n = strings.TrimSuffix(strings.TrimSpace(n), "."); n != "" {
			out = append(out, `(?i)`+regexp.QuoteMeta(n)+tail)
		}
	}
	return out
}

// headers is the view's one unrolled/secure: the Host check above, and the
// security headers every answer carries, the page's and the API's alike.
// HostsProxyHeaders stays empty, since a named header would stand in for the
// Host and a rebinding page can send any header, and IsDevelopment stays
// false, since it skips the Host check.
func (g Guard) headers() *secure.Secure {
	s := secure.New(secure.Options{
		AllowedHosts:            hostPatterns(g.Hosts),
		AllowedHostsAreRegex:    true,
		ContentSecurityPolicy:   web.CSP,
		ContentTypeNosniff:      true,
		ReferrerPolicy:          "no-referrer",
		CustomFrameOptionsValue: "SAMEORIGIN",
	})
	s.SetBadHostHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.Log.Warn("a request named a host the view does not answer to", "host", r.Host)
		refuse(w, http.StatusMisdirectedRequest, "the view answers on loopback and the names machine.toml gives it, and not to "+r.Host)
	}))
	return s
}

func errorJSON(msg string) string {
	var b strings.Builder
	_ = api.Encode(&b, "", api.Error{Schema: api.Schema, Error: msg}) //nolint:errcheck // into a buffer; the guard's own words, which name no folder
	return b.String()
}

// refuse writes the contract's Error with code.
func refuse(w http.ResponseWriter, code int, msg string) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_, _ = w.Write([]byte(errorJSON(msg)))
}
