package view

// The contract's routes, on the one loopback server:
// every shape as JSON, read afresh on each request, and /api/v1/events, which
// says when to read one again and carries no state of its own.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	sse "github.com/tmaxmax/go-sse"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/view/read"
)

// Options are what the server is built from.
type Options struct {
	Reader  *read.Reader
	Version string
	// Pages serves / and /p/<project>/: the page the web front builds. Nil
	// is the placeholder.
	Pages http.Handler
	// Poll is how often /api/v1/events looks for a change, and Ping how often
	// it writes a comment to keep a proxy from closing the stream.
	Poll, Ping time.Duration
	// Done ends every open event stream, so a shutdown is not held up.
	Done <-chan struct{}
	// Guard is the front door: the hosts, the limits, the log (guard.go).
	Guard Guard
}

// Server is the view: the pages and the contract's routes, read-only.
func Server(o Options) http.Handler {
	if o.Poll <= 0 {
		o.Poll = 2 * time.Second
	}
	if o.Ping <= 0 {
		o.Ping = 15 * time.Second
	}
	pages := o.Pages
	if pages == nil {
		pages = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(placeholder))
		})
	}
	s := &server{o: o}
	if o.Reader != nil {
		s.home = o.Reader.Config().Dirs.Home
	}
	answer := answerer(s.home)
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+api.RouteHealth, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, api.Health{Name: "skein", Version: o.Version, Schema: api.Schema}, nil)
	})
	mux.HandleFunc("GET "+api.RouteProjects, traced(func(w http.ResponseWriter, r *http.Request) {
		v, err := o.Reader.Home(r.Context())
		answer(w, v, err)
	}))
	mux.HandleFunc("GET "+api.RouteRegistry, func(w http.ResponseWriter, _ *http.Request) {
		v, err := o.Reader.Registry()
		answer(w, v, err)
	})
	mux.HandleFunc("GET "+api.RouteSnapshot, traced(func(w http.ResponseWriter, r *http.Request) {
		at, err := when(r.URL.Query(), "at")
		if err != nil {
			answer(w, nil, err)
			return
		}
		v, err := o.Reader.Snapshot(r.Context(), r.PathValue("project"), at)
		answer(w, v, err)
	}))
	mux.HandleFunc("GET "+api.RouteAgent, traced(func(w http.ResponseWriter, r *http.Request) {
		win, err := window(r.URL.Query())
		if err != nil {
			answer(w, nil, err)
			return
		}
		v, err := o.Reader.Agent(r.Context(), r.PathValue("project"), r.PathValue("agent"), win)
		answer(w, v, err)
	}))
	mux.HandleFunc("GET "+api.RouteHistory, traced(func(w http.ResponseWriter, r *http.Request) {
		win, err := window(r.URL.Query())
		if err != nil {
			answer(w, nil, err)
			return
		}
		v, err := o.Reader.History(r.Context(), r.PathValue("project"), win, r.URL.Query().Get("bucket"))
		answer(w, v, err)
	}))
	mux.HandleFunc("GET "+api.RouteRelations, traced(func(w http.ResponseWriter, r *http.Request) {
		win, err := window(r.URL.Query())
		agent := r.URL.Query().Get("agent")
		if err == nil && agent == "" {
			err = read.Fail(read.ErrBadRequest, "relations needs ?agent=")
		}
		if err != nil {
			answer(w, nil, err)
			return
		}
		v, err := o.Reader.Relations(r.Context(), r.PathValue("project"), agent, win)
		answer(w, v, err)
	}))
	mux.HandleFunc("GET "+api.RouteCapacity, traced(func(w http.ResponseWriter, r *http.Request) {
		// without ?profile= the first of machine.toml's, so a page can offer the rest
		v, err := o.Reader.Capacity(r.Context(), r.URL.Query().Get("profile"))
		answer(w, v, err)
	}))
	mux.HandleFunc("GET "+api.RouteEvents, s.events)
	mux.HandleFunc("GET "+api.Prefix+"/", func(w http.ResponseWriter, r *http.Request) {
		answer(w, nil, read.Fail(read.ErrNotServed, "%s is not a route of the view's contract", r.URL.Path))
	})
	// A path under /api but not under the contract's prefix was served before
	// the routes moved; it is answered, never served, with the route it is now.
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) {
		answer(w, nil, read.Fail(read.ErrNotServed, "%s", moved(mux, r)))
	})
	mux.HandleFunc("GET "+api.RouteProject, pages.ServeHTTP)
	// without its slash the page's handler sends it on relatively; the mux's own
	// redirect would be absolute, and lose the prefix tailscale serve puts in front
	mux.HandleFunc("GET /p/{project}", pages.ServeHTTP)
	// The page's own files, beside the pages (internal/surfaces/view/web).
	mux.HandleFunc("GET /_astro/", pages.ServeHTTP)
	for _, icon := range []string{"skein.svg", "favicon-16.png", "favicon-32.png", "favicon-48.png", "apple-touch-icon.png"} {
		mux.HandleFunc("GET /"+icon, pages.ServeHTTP)
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		// A project is a path, which a bookmark and tailscale serve
		// --set-path treat as a place; a query is sent to it.
		if p := r.URL.Query().Get("project"); p != "" {
			// relative, so the prefix tailscale serve --set-path puts in front holds
			w.Header().Set("Location", "p/"+url.PathEscape(p)+"/")
			w.WriteHeader(http.StatusFound)
			return
		}
		pages.ServeHTTP(w, r)
	})
	return o.Guard.Wrap(readOnly(mux))
}

type server struct {
	o Options
	// home is the person's home folder, written ~ in every answer: the
	// reader's, from the folders skein read at its start (#3455).
	home string
}

// moved is why r, a path under /api outside the contract's prefix, is no
// route: the contract's routes are under api.Prefix, and when the same path
// there is one of them, it is named.
func moved(mux *http.ServeMux, r *http.Request) string {
	is := api.Prefix + strings.TrimPrefix(r.URL.Path, "/api")
	v1 := r.Clone(r.Context())
	v1.URL = &url.URL{Path: is}
	if _, pattern := mux.Handler(v1); pattern != "" && pattern != "GET "+api.Prefix+"/" && strings.HasPrefix(pattern, "GET "+api.Prefix+"/") {
		return fmt.Sprintf("%s is not a route of the view's contract: its routes are under %s, and this one is %s", r.URL.Path, api.Prefix, is)
	}
	return fmt.Sprintf("%s is not a route of the view's contract, whose routes are under %s", r.URL.Path, api.Prefix)
}

// traced is h with a read.Trace on its request, whose per-source times go
// out in Server-Timing with the answer.
func traced(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := &read.Trace{}
		h(&timingWriter{ResponseWriter: w, t: t}, r.WithContext(read.WithTrace(r.Context(), t)))
	}
}

// timingWriter sets Server-Timing as the answer starts, when the reads are
// done and the headers can still be set.
type timingWriter struct {
	http.ResponseWriter
	t    *read.Trace
	sent bool
}

func (w *timingWriter) stamp() {
	if w.sent {
		return
	}
	w.sent = true
	if v := w.t.Header(); v != "" {
		w.Header().Set("Server-Timing", v)
	}
}

// WriteHeader stamps Server-Timing before the status goes out.
func (w *timingWriter) WriteHeader(code int) {
	w.stamp()
	w.ResponseWriter.WriteHeader(code)
}

// Write stamps Server-Timing before the first byte goes out.
func (w *timingWriter) Write(b []byte) (int, error) {
	w.stamp()
	return w.ResponseWriter.Write(b)
}

// answerer is answer with home, the person's home folder, written ~ in
// every answer.
func answerer(home string) func(http.ResponseWriter, any, error) {
	return func(w http.ResponseWriter, v any, err error) { answer(w, home, v, err) }
}

// answer writes v, or err as an api.Error with the status that fits it,
// home written ~.
func answer(w http.ResponseWriter, home string, v any, err error) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if err != nil {
		code := http.StatusInternalServerError
		switch {
		case errors.Is(err, read.ErrBadRequest):
			code = http.StatusBadRequest
		case errors.Is(err, read.ErrNotServed), errors.Is(err, read.ErrNoProfile), errors.Is(err, machine.ErrNoConfig):
			code = http.StatusNotFound
		}
		e := api.Error{Schema: api.Schema, Error: err.Error()}
		switch {
		case errors.Is(err, read.ErrWindowCap):
			e.Code = api.CodeWindowCap
		case errors.Is(err, read.ErrPageLimit):
			e.Code = api.CodePageLimit
		}
		w.WriteHeader(code)
		_ = api.Encode(w, home, e) //nolint:errcheck // the status is sent; a write that fails has no one left to tell
		return
	}
	_ = api.Encode(w, home, v) //nolint:errcheck // a write the client dropped has no one to tell, as on main (#3455: the line only takes the run's Dirs)
}

// when is the RFC 3339 time in q's key, zero when it is not set.
func when(q url.Values, key string) (time.Time, error) {
	s := q.Get(key)
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, read.Fail(read.ErrBadRequest, "%s=%q is not an RFC 3339 time, such as 2026-10-21T13:00:00Z", key, s)
	}
	return t, nil
}

func window(q url.Values) (read.Window, error) {
	from, err := when(q, "from")
	if err != nil {
		return read.Window{}, err
	}
	to, err := when(q, "to")
	return read.Window{From: from, To: to}, err
}

// events is /api/v1/events: a server-sent event whenever a project's files
// or home's change. It says what to read again and never the new values,
// so a missed one costs a refresh.
func (s *server) events(w http.ResponseWriter, r *http.Request) {
	sess, err := sse.Upgrade(w, r)
	if err != nil {
		answer(w, s.home, nil, errors.New("this connection cannot stream"))
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	// The baseline is read before the stream opens: a client that has its
	// headers knows every change after it is seen.
	home, projects := s.o.Reader.Signatures()
	if send(sess, comment(fmt.Sprintf("skein view, contract schema %d", api.Schema))) != nil {
		return
	}
	poll, ping := time.NewTicker(s.o.Poll), time.NewTicker(s.o.Ping)
	defer poll.Stop()
	defer ping.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.o.Done:
			return
		case <-ping.C:
			if send(sess, comment("ping")) != nil {
				return
			}
		case <-poll.C:
			h2, p2 := s.o.Reader.Signatures()
			now := s.o.Reader.Config().Now().UTC()
			if err := changes(ctx, sess, s.home, now, projects, p2); err != nil {
				return
			}
			if h2 != home {
				if err := sendChange(sess, s.home, api.Change{At: now, What: "home"}); err != nil {
					return
				}
			}
			home, projects = h2, p2
			if sess.Flush() != nil {
				return
			}
		}
	}
}

// comment is a message of one comment line, which a client reads as none.
func comment(text string) *sse.Message {
	m := &sse.Message{}
	m.AppendComment(text)
	return m
}

// send writes m and flushes it.
func send(sess *sse.Session, m *sse.Message) error {
	if err := sess.Send(m); err != nil {
		return err
	}
	return sess.Flush()
}

// sendChange writes c as the contract's change event, unflushed, home
// written ~.
func sendChange(sess *sse.Session, home string, c api.Change) error {
	data, err := api.ChangeData(home, c)
	if err != nil {
		return err
	}
	m := &sse.Message{Type: sse.Type(api.ChangeEvent)}
	m.AppendData(string(data))
	return sess.Send(m)
}

// changes sends a snapshot change for every project whose signature moved
// or that came or went.
func changes(ctx context.Context, sess *sse.Session, home string, now time.Time, was, is map[string]string) error {
	names := map[string]bool{}
	for n := range was {
		names[n] = true
	}
	for n := range is {
		names[n] = true
	}
	for _, n := range sortedKeys(names) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if was[n] != is[n] {
			if err := sendChange(sess, home, api.Change{Project: n, At: now, What: "snapshot"}); err != nil {
				return err
			}
		}
	}
	return nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// placeholder is the page served when Pages is nil.
const placeholder = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>skein view</title>
<style>:root{color-scheme:light dark}body{font:15px/1.5 system-ui,sans-serif;margin:0 16px;max-width:60rem}pre{white-space:pre-wrap}</style>
</head><body>
<h1>skein</h1>
<p>This is what <code>/api/v1/projects</code> answers.</p>
<pre id="state">reading</pre>
<script>
fetch('/api/v1/projects').then(r => r.json())
  .then(s => { document.getElementById('state').textContent = JSON.stringify(s, null, 2) })
  .catch(e => { document.getElementById('state').textContent = 'could not read: ' + e.message })
</script>
</body></html>
`
