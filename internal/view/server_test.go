package view

// The routes, held as golden files: testdata/golden/<name>.json is what
// each route answers over the made-up acme fleet of internal/view/read's
// testdata, at 13:00 UTC on 2026-10-21. SKEIN_GOLDEN=write go test
// ./internal/view/ (make goldens) writes them again, so a change to what
// the server answers is a reviewed change to these files.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/factfeed"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

func fixtureServer(t testing.TB, edit func(*read.Config)) http.Handler {
	t.Helper()
	cfg := readtest.Config(t)
	if edit != nil {
		edit(&cfg)
	}
	return Server(Options{Reader: read.New(cfg), Version: "v0.1.0", Poll: 10 * time.Millisecond, Ping: 15 * time.Millisecond})
}

func get(t testing.TB, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, local(httptest.NewRequest(http.MethodGet, path, nil)))
	return rec
}

// routes are every route the contract names, with the answers worth
// holding: the shapes, a moment in the past, and each kind of refusal.
var routes = []struct {
	name, path string
	code       int
}{
	{"health", "/healthz", 200},
	{"home", "/api/v1/projects", 200},
	{"registry", "/api/v1/registry", 200},
	{"snapshot", "/api/v1/p/acme/snapshot", 200},
	{"snapshot-past", "/api/v1/p/acme/snapshot?at=2026-10-21T12:00:00Z", 200},
	{"agent-hub", "/api/v1/p/acme/agents/hub", 200},
	{"agent-builder-2", "/api/v1/p/acme/agents/builder-2?from=2026-10-20T00:00:00Z&to=2026-10-21T13:00:00Z", 200},
	{"history-day", "/api/v1/p/acme/history?from=2026-10-18T00:00:00Z&bucket=day", 200},
	{"history-hour", "/api/v1/p/acme/history?from=2026-10-21T10:00:00Z", 200},
	{"relations", "/api/v1/p/acme/relations?agent=hub", 200},
	{"capacity", "/api/v1/capacity?profile=mini", 200},
	{"error-not-served", "/api/v1/p/shop/snapshot", 404},
	{"error-missing", "/api/v1/p/gone/snapshot", 404},
	{"error-bucket", "/api/v1/p/acme/history?bucket=week", 400},
	{"error-at", "/api/v1/p/acme/snapshot?at=yesterday", 400},
	{"error-future", "/api/v1/p/acme/snapshot?at=2027-01-01T00:00:00Z", 400},
	{"error-window", "/api/v1/p/acme/agents/hub?from=2026-10-21T13:00:00Z&to=2026-10-21T12:00:00Z", 400},
	{"error-relations", "/api/v1/p/acme/relations", 400},
	{"error-agent", "/api/v1/p/acme/agents/nobody", 404},
	{"error-profile", "/api/v1/capacity?profile=studio", 404},
	{"capacity-default", "/api/v1/capacity", 200},
	{"error-route", "/api/v1/state", 404},
}

// What it costs when this fails: the page reads a shape the server no
// longer answers, or a number unread reads as 0.
func TestEveryRouteIsItsGoldenFile(t *testing.T) {
	// a home the fixtures are not under, so a checkout under ~ answers as one anywhere else
	t.Setenv("HOME", t.TempDir())
	h := fixtureServer(t, nil)
	readtest.Exists(t, filepath.Join(readtest.Root(), "claude", "sessions", "4101.json"))
	goldens(t, h)
}

// A view that reads its transcripts on from a fleet's record answers every
// route as its golden file says, cold while the worker's feeder writes the
// record and from the record it wrote alike, so emptying the record
// changes no answer.
//
// What it costs when this fails: the view says one thing cold and another
// once the record is warm, and nobody can tell which is true.
func TestEveryRouteIsItsGoldenFileThroughTheRecord(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	rows, cfg := &factfake.FactRows{}, readtest.Config(t)
	fr := spec.FactRead{Format: transcript.Reader{}.CheckpointVersion(), Steps: transcript.Reader{}.MaxSteps(), Messages: transcript.Reader{}.MaxMessages()}
	acme := func() []string { return []string{"acme"} }
	t.Run("cold, as the worker feeds the record", func(t *testing.T) { //nolint:paralleltest // serial: the next start reads what this one wrote
		c := cfg
		c.Owners = read.NewSessionOwners()
		// the worker's feeder, standing in: the one writer of the record
		f := factfeed.New(t.Context(), factfeed.Options{Rows: rows, Fleets: acme, Resolve: c.Owners.Resolve, Machine: "box", Read: fr})
		c.Store = f
		goldens(t, Server(Options{Reader: read.New(c), Version: "v0.1.0", Poll: 10 * time.Millisecond, Ping: 15 * time.Millisecond}))
		if err := f.Close(t.Context()); err != nil {
			t.Errorf("the record: %v", err)
		}
	})
	t.Run("from the record", func(t *testing.T) { //nolint:paralleltest // serial: reads what the start before wrote
		c := cfg
		c.Owners, c.Store = read.NewSessionOwners(), read.NewFactsStore(rows, acme, "box", fr)
		goldens(t, Server(Options{Reader: read.New(c), Version: "v0.1.0", Poll: 10 * time.Millisecond, Ping: 15 * time.Millisecond}))
	})
}

// goldens holds every route h answers to its golden file, or writes them
// under SKEIN_GOLDEN=write.
func goldens(t *testing.T, h http.Handler) {
	t.Helper()
	root := readtest.Root()
	for _, r := range routes {
		rec := get(t, h, r.path)
		if rec.Code != r.code {
			t.Errorf("%s: %d, want %d:\n%s", r.path, rec.Code, r.code, rec.Body)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s: Content-Type %q", r.path, ct)
		}
		body := strings.ReplaceAll(rec.Body.String(), root, "$TESTDATA")
		var v any
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Errorf("%s: not JSON: %v", r.path, err)
		}
		golden := filepath.Join("testdata", "golden", r.name+".json")
		if os.Getenv("SKEIN_GOLDEN") == "write" {
			if err := os.MkdirAll(filepath.Dir(golden), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(golden, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatalf("%s: %v (make goldens writes it)", golden, err)
		}
		if body != string(want) {
			t.Errorf("%s answers differently from %s. If the change is meant, make goldens and review the diff.\n%s", r.path, golden, firstDiff(string(want), body))
		}
	}
}

func firstDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(w) || i < len(g); i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			return fmt.Sprintf("line %d:\nwant %s\ngot  %s", i+1, a, b)
		}
	}
	return ""
}

// Every golden reads back into its shape, so a golden that drifted from the
// contract's types fails here and not in the page.
// No answer carries the home folder's path, which names the person: an
// error's message, an unread reason and every path are written from ~. Here
// the fixtures are under the home the reader's folders name, and machine.toml
// is missing from ~/.config.
//
// What it costs when this fails: the page shows a user name to anyone who can
// see the screen, or a screenshot of it.
func TestNoAnswerCarriesTheHomeFolder(t *testing.T) {
	home, err := filepath.Abs(filepath.Join(readtest.Root(), ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, missing := range []bool{false, true} {
		h := fixtureServer(t, func(c *read.Config) {
			c.Dirs.Home = home
			if missing {
				c.MachineFile = filepath.Join(home, ".config", "skein", "machine.toml")
			}
		})
		for _, r := range routes {
			if body := get(t, h, r.path).Body.String(); strings.Contains(body, home) {
				t.Errorf("%s (machine.toml missing: %v) carries %s:\n%s", r.path, missing, home, body)
			}
		}
		if body := get(t, h, api.RouteCapacity).Body.String(); missing && !strings.Contains(body, "~/.config/skein/machine.toml: no machine.toml") {
			t.Errorf("%s without machine.toml does not name it from ~:\n%s", api.RouteCapacity, body)
		}
	}
}

func TestEveryGoldenReadsBackIntoItsShape(t *testing.T) {
	shapes := map[string]any{"health": &api.Health{}, "home": &api.Home{}, "registry": &api.Registry{}, "snapshot": &api.Snapshot{}, "snapshot-past": &api.Snapshot{},
		"agent-hub": &api.AgentDetail{}, "agent-builder-2": &api.AgentDetail{}, "history-day": &api.History{}, "history-hour": &api.History{},
		"relations": &api.Relations{}, "capacity": &api.Capacity{}, "capacity-default": &api.Capacity{}}
	for _, r := range routes {
		v, ok := shapes[r.name]
		if !ok {
			v = &api.Error{}
		}
		b, err := os.ReadFile(filepath.Join("testdata", "golden", r.name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		dec := json.NewDecoder(strings.NewReader(string(b)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(v); err != nil {
			t.Errorf("%s: %v", r.name, err)
		}
	}
}

// The view changes nothing: every method but GET and HEAD is refused
// on every route.
func TestTheServerIsReadOnly(t *testing.T) {
	h := fixtureServer(t, nil)
	for _, r := range routes {
		for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, local(httptest.NewRequest(m, r.path, strings.NewReader("{}"))))
			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s %s: %d", m, r.path, rec.Code)
			}
		}
	}
	// /p/acme too: the page handler sends it on relatively, where the mux would redirect absolutely
	for _, path := range []string{"/", "/p/acme/", "/p/acme", "/_astro/x.js", "/skein.svg", "/favicon-16.png", "/favicon-32.png", "/favicon-48.png", "/apple-touch-icon.png"} {
		if rec := get(t, h, path); rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>skein view</title>") {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	// relative, so a prefix in front of the view holds (tailscale serve --set-path)
	if rec := get(t, h, "/?project=acme"); rec.Code != http.StatusFound || rec.Header().Get("Location") != "p/acme/" {
		t.Errorf("?project= is not sent to its path: %d %s", rec.Code, rec.Header().Get("Location"))
	}
}

// The server answers on a loopback listener and stops cleanly when its
// context ends. The port is the kernel's free one, read back from the
// listener, so another listener on any port cannot fail it, and nothing
// waits: the listener is bound before serve starts. What Listen refuses to
// bind is TestTheViewListensOnLoopbackOnly's; port 0 is ListenAddr's refusal
// too, so the test binds through bind, the part of Listen after the check.
func TestTheServerAnswersOnLoopbackAndStops(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets XDG_STATE_HOME
	h := fixtureServer(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	l, err := bind(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- serve(ctx, []*listen.Listener{l}, h, nil) }()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+l.Addr().String()+"/healthz", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("the view did not answer on loopback: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("/healthz: %d", resp.StatusCode)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("serve: %v", err)
	}
}

// /api/v1/events says which project to read again when its files change, and
// carries no state of its own.
//
// What it costs when this fails: the page shows a fleet as it was until a
// person reloads it.
func TestEventsSayWhatToReadAgain(t *testing.T) {
	claude := t.TempDir()
	if err := copyDir(filepath.Join(readtest.Root(), "claude"), claude); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	cfg := readtest.Config(t)
	cfg.ClaudeDir, cfg.ClaudeHome = claude, claude
	h := Server(Options{Reader: read.New(cfg), Poll: 10 * time.Millisecond, Ping: 5 * time.Millisecond, Done: done})
	srv := httptest.NewServer(h)
	defer srv.Close()
	resp, err := http.Get(srv.URL + api.RouteEvents) //nolint:noctx // a test's own server
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type %q", ct)
	}
	lines := make(chan string, 100)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	// The stream's headers arrive after the server took its baseline, so a write
	// from here is a change: no sleep to guess how long that takes.
	tx := filepath.Join(claude, "projects", "-acme-home-agents-hub", "11111111-1111-4111-8111-111111111111.jsonl")
	f, err := os.OpenFile(tx, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"user","timestamp":"2026-10-21T13:00:01Z","message":{"role":"user","content":"next"}}` + "\n")
	_ = f.Close()
	var gotProject, gotHome, gotPing bool
	deadline := time.After(3 * time.Second)
	for !gotProject || !gotHome || !gotPing {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("the stream ended")
			}
			if l == ": ping" {
				gotPing = true
			}
			if data, ok := strings.CutPrefix(l, "data: "); ok {
				var c api.Change
				if err := json.Unmarshal([]byte(data), &c); err != nil {
					t.Fatalf("%q: %v", data, err)
				}
				gotProject = gotProject || c.Project == "acme" && c.What == "snapshot"
				gotHome = gotHome || c.What == "home"
				if c.Project == "tidy" {
					t.Errorf("tidy changed nothing and was sent: %+v", c)
				}
			}
		case <-deadline:
			t.Fatalf("project %v, home %v, ping %v", gotProject, gotHome, gotPing)
		}
	}
	close(done)
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o700)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o600)
	})
}

// Many requests at once share one reader's caches: under -race, none of
// them may touch what another is writing.
func TestManyRequestsAtOnceShareTheReader(t *testing.T) {
	h := fixtureServer(t, func(c *read.Config) { c.ProcTTL, c.GitTTL = 0, 0 })
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, r := range routes {
				if rec := get(t, h, r.path); rec.Code != r.code {
					t.Errorf("%s: %d", r.path, rec.Code)
				}
			}
		}()
	}
	wg.Wait()
}

// A route that reads says how long each source took, in Server-Timing,
// so a slow first load names the source that made it slow.
//
// What it costs when this fails: a slow first load is a guess again, and a
// profile is the only way to see which source did it.
func TestARouteSaysWhatEachSourceCost(t *testing.T) {
	h := fixtureServer(t, nil)
	for path, want := range map[string][]string{
		"/api/v1/projects":              {"records", "proc", "accounts", "transcripts"},
		"/api/v1/p/acme/snapshot":       {"records", "proc", "accounts", "transcripts", "git"},
		"/api/v1/p/acme/history":        {"transcripts"},
		"/api/v1/health":                nil,
		"/api/v1/p/acme/snapshot?at=no": nil,
	} {
		rec := get(t, h, path)
		got := rec.Header().Get("Server-Timing")
		for _, src := range want {
			if !strings.Contains(got, src+";dur=") {
				t.Errorf("%s: Server-Timing %q has no %s", path, got, src)
			}
		}
		if want == nil && got != "" {
			t.Errorf("%s: Server-Timing %q, want none", path, got)
		}
	}
}

// Every route of the contract is served under api.Prefix, and answers there
// what its golden file holds: the move changed the paths and no shape.
//
// What it costs when this fails: a route is left on an old path, or moving
// it changed what it answers, and the page reads a shape it was not built for.
func TestRoutesUnderV1(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, r := range []string{api.RouteProjects, api.RouteRegistry, api.RouteSnapshot, api.RouteAgent, api.RouteHistory, api.RouteRelations,
		api.RouteActivity, api.RouteTimeline, api.RouteSamples, api.RouteCapacity, api.RouteEvents} {
		if !strings.HasPrefix(r, api.Prefix+"/") {
			t.Errorf("the route %s is not under %s", r, api.Prefix)
		}
	}
	h := fixtureServer(t, nil)
	root := readtest.Root()
	for _, r := range routes {
		if r.code != http.StatusOK || r.path == api.RouteHealth {
			continue
		}
		if !strings.HasPrefix(r.path, api.Prefix+"/") {
			t.Errorf("%s: the route is not under %s", r.path, api.Prefix)
			continue
		}
		rec := get(t, h, r.path)
		want, err := os.ReadFile(filepath.Join("testdata", "golden", r.name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if body := strings.ReplaceAll(rec.Body.String(), root, "$TESTDATA"); rec.Code != http.StatusOK || body != string(want) {
			t.Errorf("%s: %d, and not what %s.json holds:\n%s", r.path, rec.Code, r.name, body)
		}
	}
}

// A path the routes had before they moved under api.Prefix is answered with
// the contract's Error, a 404 that names the route it is now, and no handler
// reads anything for it. A path that is no route under api.Prefix either
// says where the routes are.
//
// What it costs when this fails: an old path is still served, as an alias
// nobody tests, or it is refused without saying where the route went.
func TestOldPathsAreGone(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets XDG_STATE_HOME
	h := fixtureServer(t, nil)
	paths := map[string]string{"/api/state": ""}
	for _, r := range routes {
		if v1, ok := strings.CutPrefix(r.path, api.Prefix+"/"); ok && r.name != "error-route" {
			old := "/api/" + v1
			is, _, _ := strings.Cut(r.path, "?")
			paths[old] = is
		}
	}
	paths["/api/events"] = api.RouteEvents
	for old, is := range paths {
		rec := get(t, h, old)
		path, _, _ := strings.Cut(old, "?")
		want := path + " is not a route of the view's contract, whose routes are under " + api.Prefix
		if is != "" {
			want = path + " is not a route of the view's contract: its routes are under " + api.Prefix + ", and this one is " + is
		}
		var e api.Error
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || rec.Code != http.StatusNotFound || e.Error != want {
			t.Errorf("%s: %d %.300q, want 404 %q", old, rec.Code, rec.Body, want)
		}
		if st := rec.Header().Get("Server-Timing"); st != "" || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s: a handler served it: Server-Timing %q, Content-Type %q", old, st, rec.Header().Get("Content-Type"))
		}
	}
}
