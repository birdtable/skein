package phase

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

var now = time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)

// acme is the test roster, project acme. Each read is handed a state
// folder of its own (stateDirs): a machine with a real acme project on it
// has a phase cached under that name, and a test that read it saw a phase
// where none was given.
func acme(t *testing.T) *formation.Formation {
	t.Helper()
	f, err := rostertree.LoadRoster(paths.Dirs{}, "testdata/acme.toml")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// stateDirs is skein's folders for one read: a temp state folder, and a
// home the clones are placed under.
func stateDirs(t *testing.T) paths.Dirs {
	t.Helper()
	return paths.Dirs{State: t.TempDir(), Home: "/u", Data: "/u/.local/share/skein"}
}

func clock(at time.Time) func() time.Time { return func() time.Time { return at } }

// A fetch failing, a file that is no phase file, and a phase with no table
// are each unread, and an unread phase lets no push through and no question
// out.
//
// What it costs when this fails: a typo in phase.json opens the gate.
func TestEveryUnreadPhaseRefuses(t *testing.T) {
	f := acme(t)
	for name, src := range map[string]*Fake{
		"404":           {Err: errors.New("fatal: path 'phase.json' does not exist in 'origin/HEAD'")},
		"empty object":  {Body: []byte(`{}`)},
		"no decision":   {Body: []byte(`{"phase":"paused"}`)},
		"unknown phase": {Body: []byte(`{"phase":"logging-only","decision":"ruling-9"}`)},
		"not json":      {Body: []byte(`paused`)},
	} {
		r := Read(context.Background(), f, src, Options{Fetch: true, Now: clock(now), Dirs: stateDirs(t)})
		if r.Known() || r.RepoAllowed("acme/hq") || r.MayAsk("builder-2", "builder") && name != "" && r.Unattended() {
			t.Errorf("%s: read as known: %+v", name, r)
		}
		if r.RepoAllowed("acme/hq") {
			t.Errorf("%s: an unread phase let a push through", name)
		}
		if !strings.HasPrefix(r.Line(), "unread: ") {
			t.Errorf("%s: %q", name, r.Line())
		}
	}
}

// A paused phase lets a push reach only its repos, lets the hub ask and
// nobody else, and is cached for max_age so the next reader needs no fetch.
func TestAPausedPhaseAndItsCache(t *testing.T) {
	dirs := stateDirs(t)
	f := acme(t)
	src := &Fake{Body: []byte(`{"phase":"paused","since":"2026-10-21","decision":"ruling-12","why":"the fleet waits for a ruling"}`)}
	r := Read(context.Background(), f, src, Options{Dirs: dirs, Fetch: true, Now: clock(now)})
	if !r.Known() || !r.Unattended() || r.Stale {
		t.Fatalf("%+v", r)
	}
	if !r.RepoAllowed("acme/hq") || r.RepoAllowed("acme/shop") {
		t.Error("the paused phase's repos")
	}
	if !r.MayAsk("hub", "lead") || r.MayAsk("builder-2", "builder") {
		t.Error("ask = [hub]")
	}
	if got := r.Line(); got != "paused, since 2026-10-21 (ruling-12): the fleet waits for a ruling" {
		t.Errorf("%q", got)
	}
	if got := r.Allows(); got != "starts nothing; pushes to acme/hq; unattended: questions go to your lead, not a person" {
		t.Errorf("%q", got)
	}
	again := Read(context.Background(), f, src, Options{Dirs: dirs, Now: clock(now.Add(9 * time.Minute))})
	if !again.Known() || src.Calls != 1 {
		t.Errorf("a cache younger than max_age was not used: %d calls, %+v", src.Calls, again)
	}
	late := Read(context.Background(), f, src, Options{Dirs: dirs, Now: clock(now.Add(11 * time.Minute))})
	if late.Known() || src.Fetched != 1 {
		t.Errorf("a cache past max_age, with no fetch allowed, was read as known: %+v", late)
	}
	src.Err = errors.New("timeout")
	stale := Read(context.Background(), f, &Fake{Body: src.Body, Err: nil}, Options{Dirs: dirs, TakeStale: true, Now: clock(now.Add(time.Hour))})
	if !stale.Known() || !stale.Stale || !strings.Contains(stale.Line(), "as of the last fetch") {
		t.Errorf("the brief's stale read: %+v", stale)
	}
	failing := &Fake{Err: errors.New("timeout")}
	if r := Read(context.Background(), f, failing, Options{Dirs: dirs, Fetch: true, TakeStale: true, Now: clock(now.Add(time.Hour))}); r.Known() {
		t.Error("nothing read at all was known")
	}
}

// A project with no [phase] is always building: nothing is gated and any
// agent may ask.
func TestNoPhaseIsAlwaysBuilding(t *testing.T) {
	f, err := rostertree.ParseRoster("skein.toml", []byte("project = \"tidy\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nbuilder = { kind = \"builder\", repo = \"me/tidy\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	r := Read(context.Background(), f, nil, Options{})
	if r.Configured || !r.RepoAllowed("me/tidy") || !r.MayAsk("builder", "builder") || r.Line() != "" || r.Allows() != "" {
		t.Errorf("%+v", r)
	}
	if s, err := SourceOf(stateDirs(t), f); s != nil || err != nil {
		t.Error("a source for no [phase]")
	}
	if s, err := SourceOf(stateDirs(t), acme(t)); err != nil || !strings.HasSuffix(filepath.ToSlash(s.(Git).Clone), "repos/acme/hq") {
		t.Errorf("%v %v", s, err)
	}
	if r := Read(context.Background(), acme(t), nil, Options{Dirs: stateDirs(t)}); r.Known() {
		t.Error("no source was read as a phase")
	}
}

// Parse never panics, and a phase file it takes has a phase and a decision.
func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"phase":"paused","decision":"ruling-12"}`))
	f.Add([]byte(`{"phase":" ","decision":"x"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := Parse(b)
		if err == nil && (p.Phase == "" || p.Decision == "") {
			t.Errorf("%+v", p)
		}
	})
}

// A reading from the cache says so, and keeps when the remote said it; a fresh read (plan's and
// up's) goes to the source past a cache younger than max_age, caches what it read, and takes
// that cache only when the source can't be read, saying it is cached.
//
// What it costs when this fails: phase.json flips to building on the remote, and plan holds
// the leads for minutes on the paused phase it cached, printed as if it were live.
func TestACachedPhaseSaysSoAndAFreshReadGoesToTheSource(t *testing.T) {
	t.Parallel()
	f, dirs := acme(t), stateDirs(t)
	paused := &Fake{Body: []byte(`{"phase":"paused","since":"2026-10-21","decision":"ruling-12"}`)}
	if r := Read(context.Background(), f, paused, Options{Dirs: dirs, Fetch: true, Now: clock(now)}); !r.Known() || r.Cached {
		t.Fatalf("the first read, from the source: known %v, cached %v: %v", r.Known(), r.Cached, r.Err)
	}
	building := &Fake{Body: []byte(`{"phase":"building","since":"2026-10-21","decision":"ruling-13"}`)}
	later := clock(now.Add(2 * time.Minute))
	cached := Read(context.Background(), f, building, Options{Dirs: dirs, Fetch: true, Now: later})
	if !cached.Cached || cached.File.Phase != "paused" || !cached.At.Equal(now) || building.Calls != 0 {
		t.Errorf("a read inside max_age: cached %v, phase %q, at %v, source read %d times; want the cache's paused, at %v, the source unread",
			cached.Cached, cached.File.Phase, cached.At, building.Calls, now)
	}
	fresh := Read(context.Background(), f, building, Options{Dirs: dirs, Fetch: true, Fresh: true, Now: later})
	if fresh.Cached || fresh.File.Phase != "building" || building.Fetched != 1 {
		t.Errorf("a fresh read: cached %v, phase %q, fetched %d; want the source's building, fetched once", fresh.Cached, fresh.File.Phase, building.Fetched)
	}
	if again := Read(context.Background(), f, nil, Options{Dirs: dirs, Fetch: true, Now: later}); again.File.Phase != "building" || !again.Cached {
		t.Errorf("the read after a fresh one: phase %q, cached %v; want the building it cached", again.File.Phase, again.Cached)
	}
	down := &Fake{Err: errors.New("timeout")}
	if r := Read(context.Background(), f, down, Options{Dirs: dirs, Fetch: true, Fresh: true, Now: clock(now.Add(5 * time.Minute))}); !r.Known() || !r.Cached || r.File.Phase != "building" {
		t.Errorf("a fresh read whose source is down: known %v, cached %v, phase %q; want the young cache, said to be cached", r.Known(), r.Cached, r.File.Phase)
	}
	if r := Read(context.Background(), f, down, Options{Dirs: dirs, Fetch: true, Fresh: true, Now: clock(now.Add(time.Hour))}); r.Known() {
		t.Errorf("a fresh read whose source is down and whose cache is past max_age read as known: %+v", r)
	}
}

// A phase cache file that has not moved is read once, and one rewritten is
// read again.
//
// What it costs when this fails: either every tool call of every agent reads
// and parses phase.json again, or a changed phase is not seen.
func TestAPhaseCacheFileIsReadOnceUntilItMoves(t *testing.T) {
	t.Parallel()
	dirs := stateDirs(t)
	path, err := CachePath(dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	put := func(body string, size int) {
		t.Helper()
		if err := writeCache(path, cached{At: now, Body: []byte(body + strings.Repeat(" ", size))}); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	put(`{"phase":"paused"}`, 0)
	// A hit hands back the body kept for this path, the same bytes each time;
	// a miss reads and parses the file again, a body of its own. Counting
	// the distinct bodies is per path: caches.Counts() is the package's, and
	// a parallel test's reads move it.
	bodies := map[*byte]bool{}
	for range 5 {
		c, ok := readCache(path)
		if !ok || !strings.Contains(string(c.Body), "paused") {
			t.Fatalf("read %q, %v; want paused", c.Body, ok)
		}
		bodies[&c.Body[0]] = true
	}
	if len(bodies) != 1 {
		t.Errorf("five reads of an unmoved file gave %d bodies; want one, read once", len(bodies))
	}
	put(`{"phase":"building"}`, 7)
	if c, ok := readCache(path); !ok || !strings.Contains(string(c.Body), "building") {
		t.Errorf("after a rewrite read %q, %v; want building", c.Body, ok)
	}
}
