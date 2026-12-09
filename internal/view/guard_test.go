package view

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/kernel/logx"
	"github.com/birdtable/skein/internal/surfaces/view/web"
)

// local is r as a browser on this machine sends it: to loopback.
func local(r *http.Request) *http.Request {
	r.Host = "127.0.0.1:7420"
	r.RemoteAddr = "127.0.0.1:50000"
	return r
}

func isError(t *testing.T, rec *httptest.ResponseRecorder, code int) {
	t.Helper()
	var e api.Error
	if rec.Code != code || json.Unmarshal(rec.Body.Bytes(), &e) != nil || e.Schema != api.Schema || e.Error == "" || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("want the contract's Error with %d, got %d %q", code, rec.Code, rec.Body.String())
	}
}

// DNS rebinding: a page on another site that resolves its own name to
// 127.0.0.1 still sends its own name, and is refused. The view answers to
// loopback's names and addresses, the names machine.toml gives it, and any
// *.ts.net name, each with or without a port, in any case and with one
// trailing dot; X-Forwarded-Host decides nothing. A LAN address is
// written as a documentation address (RFC 5737), which names no real
// machine, so the tree's check for private names lets a file hold it.
//
// What it costs when this fails: any web page a person opens reads their
// fleet's messages through their own browser.
func TestTheViewAnswersOnlyToItsOwnNames(t *testing.T) {
	h := Guard{Hosts: []string{"box.example.com"}}.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	var answered []string
	for _, name := range []string{"localhost", "box.example.com", "box.example-tailnet.ts.net"} {
		answered = append(answered, name, name+":7420", strings.ToUpper(name), name+".", name+".:443")
	}
	// An address has no case and no root dot to take.
	answered = append(answered, "127.0.0.1", "127.0.0.1:7420", "127.1.2.3:80", "[::1]", "[::1]:7420")
	for _, host := range answered {
		for _, fwd := range []string{"", host, "evil.example"} {
			if rec := ask(h, host, fwd); rec.Code != http.StatusOK {
				t.Errorf("Host %q, X-Forwarded-Host %q: %d, want an answer", host, fwd, rec.Code)
			}
		}
	}
	for _, tc := range []struct{ host, fwd string }{
		{"evil.example", ""},
		{"evil.example:7420", "evil.example:7420"},
		{"evil.example", "localhost"},
		{"evil.example", "box.example-tailnet.ts.net"},
		{"127.0.0.1.evil.example", ""},
		{"localhost.evil.example", ""},
		{"0.0.0.0:7420", ""},
		{"[::]:7420", ""},
		{"198.51.100.20:7420", ""},
		{"", ""},
		{"127.0.0.1@evil.example", ""},
		{"evil.example/.ts.net", ""},
		{"ts.net", ""},
		{".ts.net", ""},
		{"x.example-tailnet.ts.net.evil.example", ""},
		{"evil.example@box.example.com", ""},
		{"evil box.example-tailnet.ts.net", ""},
		{"evil.example\\.ts.net", ""},
		{"box.example.com.evil.example", ""},
		{"localhost..", ""},
	} {
		rec := ask(h, tc.host, tc.fwd)
		if rec.Code == http.StatusOK {
			t.Errorf("Host %q, X-Forwarded-Host %q: answered", tc.host, tc.fwd)
		}
		isError(t, rec, http.StatusMisdirectedRequest)
	}
}

// ask sends h a GET with host and, when it is not empty, fwd as
// X-Forwarded-Host, from a loopback peer, as every peer of the view is.
func ask(h http.Handler, host, fwd string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, api.RouteProjects, nil)
	r.Host, r.RemoteAddr = host, "127.0.0.1:1"
	if fwd != "" {
		r.Header.Set("X-Forwarded-Host", fwd)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// Every answer the guard lets through carries the four headers, with the
// values the page has always had: the page's and the API's alike.
func TestEveryAnswerCarriesTheHeaders(t *testing.T) {
	h := Guard{}.Wrap(web.Handler(fstest.MapFS{
		"index.html":     {Data: []byte(`<title>skein view</title>`)},
		"project.html":   {Data: []byte(`<title>skein view</title>`)},
		"skein.svg":      {Data: []byte("<svg/>")},
		"favicon-32.png": {Data: []byte("\x89PNG")},
	}))
	want := map[string]string{
		"Content-Security-Policy": web.CSP,
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"X-Frame-Options":         "SAMEORIGIN",
	}
	for _, path := range []string{"/", "/p/acme/", "/skein.svg", "/favicon-32.png", "/nothing-here", api.RouteProjects} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, local(httptest.NewRequest(http.MethodGet, path, nil)))
		for k, v := range want {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s: %s is %q, want %q", path, k, got, v)
			}
		}
	}
}

// A handler that panics answers 500 through chi's Recoverer, with no JSON
// body, and is logged through the view's own log,
// redacted, never to stderr whole; the server keeps serving.
func TestAPanicIsA500InTheViewsLog(t *testing.T) {
	t.Parallel()
	var logged bytes.Buffer
	h := Guard{Log: logx.New(&logged)}.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom with token = abcdefghijklmnop")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, local(httptest.NewRequestWithContext(t.Context(), http.MethodGet, api.RouteProjects, nil)))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("a panic answered %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "boom") || !strings.Contains(logged.String(), "[redacted") || strings.Contains(logged.String(), "abcdefghijklmnop") {
		t.Errorf("answer %q, log %q", rec.Body.String(), logged.String())
	}
}

// At the limit, one more request is a 503 at once with Retry-After, not a
// queue: chi's Throttle with no backlog, whose body is its own text, while the
// page and its files still load; an answer
// past its time limit is a 503 in the contract's shape, and the handler's
// context has ended; the event stream has its own limit and no time limit.
func TestTheViewHoldsItsLimits(t *testing.T) {
	release := make(chan struct{})
	var started sync.WaitGroup
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			_, _ = w.Write([]byte("page"))
			return
		}
		started.Done()
		select {
		case <-release:
		case <-r.Context().Done():
		}
		_, _ = w.Write([]byte("ok"))
	})
	h := Guard{InFlight: 2, Streams: 1, Timeout: time.Minute}.Wrap(slow)
	started.Add(2)
	var done sync.WaitGroup
	for range 2 {
		done.Add(1)
		go func() {
			defer done.Done()
			h.ServeHTTP(httptest.NewRecorder(), local(httptest.NewRequestWithContext(t.Context(), http.MethodGet, api.RouteProjects, nil)))
		}()
	}
	started.Wait()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, local(httptest.NewRequestWithContext(t.Context(), http.MethodGet, api.RouteProjects, nil)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("one over the limit answered %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") != "1" {
		t.Error("no Retry-After")
	}
	// The page and its files are not held back by it: they read nothing, and a refused
	// document is a page with nothing in it (#4706). An unknown route under /api/ is
	// still an answer.
	for _, path := range []string{"/", "/p/acme/", "/_astro/page.js"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, local(httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)))
		if rec.Code != http.StatusOK || rec.Body.String() != "page" {
			t.Errorf("%s at the answers' limit answered %d %q", path, rec.Code, rec.Body.String())
		}
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, local(httptest.NewRequestWithContext(t.Context(), http.MethodGet, api.Prefix+"/nothing", nil)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("an unknown answer at the limit answered %d", rec.Code)
	}
	// A stream is not held back by the answers' limit.
	ctx, cancel := context.WithCancel(context.Background())
	started.Add(1)
	go func() {
		started.Wait()
		cancel()
	}()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, local(httptest.NewRequest(http.MethodGet, api.RouteEvents, nil)).WithContext(ctx))
	if rec.Code != 200 {
		t.Errorf("a stream at the answers' limit: %d", rec.Code)
	}
	close(release)
	done.Wait()

	ended := make(chan struct{})
	h = Guard{Timeout: 50 * time.Millisecond}.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
		close(ended)
	}))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, local(httptest.NewRequestWithContext(t.Context(), http.MethodGet, api.RouteProjects, nil)))
	isError(t, rec, http.StatusServiceUnavailable)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the handler's context did not end at the time limit")
	}
}
