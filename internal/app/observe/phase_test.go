package observe

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// readAt is when each test here reads the phase first.
func readAt() time.Time { return time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC) }

// acme is the test roster, project acme. Each read is handed a state
// folder of its own (stateDirs): a machine with a real acme project on it
// has a phase cached under that name, and a test that read it saw a phase
// where none was given.
func acme(t *testing.T) *roster.Formation {
	t.Helper()
	f, err := rostertree.LoadRoster(paths.Dirs{}, "testdata/phase.toml")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// stateDirs is skein's folders for one read: a temp state folder, and a
// home the clones are placed under.
func stateDirs(t *testing.T) paths.Dirs {
	t.Helper()
	return paths.Dirs{State: isolate.TempDir(t), Home: "/u", Data: "/u/.local/share/skein"}
}

func clock(at time.Time) func() time.Time { return func() time.Time { return at } }

// A fetch failing, a file that is no phase file, and a phase with no table
// are each unread, and an unread phase lets no push through and no question
// out.
//
// What it costs when this fails: a typo in phase.json opens the gate.
func TestEveryUnreadPhaseRefuses(t *testing.T) {
	t.Parallel()
	now := readAt()
	f := acme(t)
	for name, src := range map[string]*FakePhase{
		"404":           {Err: errors.New("fatal: path 'phase.json' does not exist in 'origin/HEAD'")},
		"empty object":  {Body: []byte(`{}`)},
		"no decision":   {Body: []byte(`{"phase":"paused"}`)},
		"unknown phase": {Body: []byte(`{"phase":"logging-only","decision":"ruling-9"}`)},
		"not json":      {Body: []byte(`paused`)},
	} {
		r := Phase(context.Background(), f, src, PhaseOptions{Fetch: true, Now: clock(now), Dirs: stateDirs(t)})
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
	t.Parallel()
	now := readAt()
	dirs := stateDirs(t)
	f := acme(t)
	src := &FakePhase{Body: []byte(`{"phase":"paused","since":"2026-10-21","decision":"ruling-12","why":"the fleet waits for a ruling"}`)}
	r := Phase(context.Background(), f, src, PhaseOptions{Dirs: dirs, Fetch: true, Now: clock(now)})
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
	again := Phase(context.Background(), f, src, PhaseOptions{Dirs: dirs, Now: clock(now.Add(9 * time.Minute))})
	if !again.Known() || src.Calls != 1 {
		t.Errorf("a cache younger than max_age was not used: %d calls, %+v", src.Calls, again)
	}
	late := Phase(context.Background(), f, src, PhaseOptions{Dirs: dirs, Now: clock(now.Add(11 * time.Minute))})
	if late.Known() || src.Fetched != 1 {
		t.Errorf("a cache past max_age, with no fetch allowed, was read as known: %+v", late)
	}
	src.Err = errors.New("timeout")
	stale := Phase(context.Background(), f, &FakePhase{Body: src.Body, Err: nil}, PhaseOptions{Dirs: dirs, TakeStale: true, Now: clock(now.Add(time.Hour))})
	if !stale.Known() || !stale.Stale || !strings.Contains(stale.Line(), "as of the last fetch") {
		t.Errorf("the brief's stale read: %+v", stale)
	}
	failing := &FakePhase{Err: errors.New("timeout")}
	if r := Phase(context.Background(), f, failing, PhaseOptions{Dirs: dirs, Fetch: true, TakeStale: true, Now: clock(now.Add(time.Hour))}); r.Known() {
		t.Error("nothing read at all was known")
	}
}

// A project with no [phase] is always building: nothing is gated and any
// agent may ask.
func TestNoPhaseIsAlwaysBuilding(t *testing.T) {
	t.Parallel()
	f, err := rostertree.ParseRoster("skein.toml", []byte("project = \"tidy\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nbuilder = { kind = \"builder\", repo = \"me/tidy\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	r := Phase(context.Background(), f, nil, PhaseOptions{})
	if r.Configured || !r.RepoAllowed("me/tidy") || !r.MayAsk("builder", "builder") || r.Line() != "" || r.Allows() != "" {
		t.Errorf("%+v", r)
	}
	if s, err := PhaseSourceOf(noGit{}, stateDirs(t), f); s != nil || err != nil {
		t.Error("a source for no [phase]")
	}
	if s, err := PhaseSourceOf(noGit{}, stateDirs(t), acme(t)); err != nil || !strings.HasSuffix(filepath.ToSlash(s.(GitPhase).Clone), "repos/acme/hq") {
		t.Errorf("%v %v", s, err)
	}
	if r := Phase(context.Background(), acme(t), nil, PhaseOptions{Dirs: stateDirs(t)}); r.Known() {
		t.Error("no source was read as a phase")
	}
}

// A reading from the cache says so, and keeps when the remote said it; a fresh read (plan's and
// up's) goes to the source past a cache younger than max_age, caches what it read, and takes
// that cache only when the source can't be read, saying it is cached.
//
// What it costs when this fails: phase.json flips to building on the remote, and plan holds
// the leads for minutes on the paused phase it cached, printed as if it were live.
func TestACachedPhaseSaysSoAndAFreshReadGoesToTheSource(t *testing.T) {
	t.Parallel()
	now := readAt()
	f, dirs := acme(t), stateDirs(t)
	paused := &FakePhase{Body: []byte(`{"phase":"paused","since":"2026-10-21","decision":"ruling-12"}`)}
	if r := Phase(context.Background(), f, paused, PhaseOptions{Dirs: dirs, Fetch: true, Now: clock(now)}); !r.Known() || r.Cached {
		t.Fatalf("the first read, from the source: known %v, cached %v: %v", r.Known(), r.Cached, r.Err)
	}
	building := &FakePhase{Body: []byte(`{"phase":"building","since":"2026-10-21","decision":"ruling-13"}`)}
	later := clock(now.Add(2 * time.Minute))
	cached := Phase(context.Background(), f, building, PhaseOptions{Dirs: dirs, Fetch: true, Now: later})
	if !cached.Cached || cached.File.Phase != "paused" || !cached.At.Equal(now) || building.Calls != 0 {
		t.Errorf("a read inside max_age: cached %v, phase %q, at %v, source read %d times; want the cache's paused, at %v, the source unread",
			cached.Cached, cached.File.Phase, cached.At, building.Calls, now)
	}
	fresh := Phase(context.Background(), f, building, PhaseOptions{Dirs: dirs, Fetch: true, Fresh: true, Now: later})
	if fresh.Cached || fresh.File.Phase != "building" || building.Fetched != 1 {
		t.Errorf("a fresh read: cached %v, phase %q, fetched %d; want the source's building, fetched once", fresh.Cached, fresh.File.Phase, building.Fetched)
	}
	if again := Phase(context.Background(), f, nil, PhaseOptions{Dirs: dirs, Fetch: true, Now: later}); again.File.Phase != "building" || !again.Cached {
		t.Errorf("the read after a fresh one: phase %q, cached %v; want the building it cached", again.File.Phase, again.Cached)
	}
	down := &FakePhase{Err: errors.New("timeout")}
	if r := Phase(context.Background(), f, down, PhaseOptions{Dirs: dirs, Fetch: true, Fresh: true, Now: clock(now.Add(5 * time.Minute))}); !r.Known() || !r.Cached || r.File.Phase != "building" {
		t.Errorf("a fresh read whose source is down: known %v, cached %v, phase %q; want the young cache, said to be cached", r.Known(), r.Cached, r.File.Phase)
	}
	if r := Phase(context.Background(), f, down, PhaseOptions{Dirs: dirs, Fetch: true, Fresh: true, Now: clock(now.Add(time.Hour))}); r.Known() {
		t.Errorf("a fresh read whose source is down and whose cache is past max_age read as known: %+v", r)
	}
}

// noGit is a spec.Git no test of a source's name calls.
type noGit struct{ spec.Git }

// phaseGit is a clone whose fetch fails with err, and which holds body.
type phaseGit struct {
	spec.Git
	err            error
	body           string
	fetched, shown int
	young          bool // it took a fetch made a moment ago as young enough
}

func (g *phaseGit) FetchIfOld(_ context.Context, _ string, age time.Duration, at time.Time) (time.Time, error) {
	g.fetched++
	g.young = at.Sub(at.Add(time.Hour)) < age || at.Sub(at) < age
	return at, g.err
}

func (g *phaseGit) Show(_ context.Context, clone, file string) ([]byte, error) {
	g.shown++
	return []byte(g.body + clone + ":" + file), nil
}

// The phase is read through the Git port: a read that may fetch always
// fetches, however lately another did, and a fetch that fails is the read's
// error, the old ref unread; one that may not fetch reads the last fetch.
//
// What it costs when this fails: a push goes by the phase of the last fetch
// while the remote is unread, and nothing says so.
func TestThePhaseIsReadThroughTheGitPort(t *testing.T) {
	t.Parallel()
	g := &phaseGit{body: "of "}
	src := GitPhase{Git: g, Clone: "hq", File: "phase.json"}
	if b, err := src.Read(t.Context(), true); err != nil || string(b) != "of hq:phase.json" || g.fetched != 1 || g.young {
		t.Errorf("a fetched read: %q, %v, %d fetches, a young fetch taken for it: %v", b, err, g.fetched, g.young)
	}
	if _, err := src.Read(t.Context(), false); err != nil || g.fetched != 1 || g.shown != 2 {
		t.Errorf("a read that may not fetch: %v, %d fetches, %d shown", err, g.fetched, g.shown)
	}
	g.err = errors.New("no remote")
	if b, err := src.Read(t.Context(), true); !errors.Is(err, g.err) || b != nil || g.shown != 2 {
		t.Errorf("a failed fetch: %q, %v, the old ref read %d times more", b, err, g.shown-2)
	}
}
