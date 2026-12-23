package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// plantedStream is the Engine's stream as a test plants its moves.
type plantedStream struct{ moves chan spec.Moved }

func (s plantedStream) Follow(context.Context, spec.StreamCursor) (<-chan spec.Moved, error) {
	return s.moves, nil
}

// statusCounter is the wired git, with each folder whose status is read
// kept by its last name, an agent's.
type statusCounter struct {
	spec.Git
	mu   sync.Mutex
	read []string
}

func (g *statusCounter) Status(ctx context.Context, dir string) (spec.Worktree, error) {
	g.mu.Lock()
	g.read = append(g.read, filepath.Base(dir))
	g.mu.Unlock()
	return g.Git.Status(ctx, dir)
}

func (g *statusCounter) taken() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	was := g.read
	g.read = nil
	return was
}

// tenAgents is a roster of ten builders, a0 to a9.
func tenAgents() string {
	var b strings.Builder
	b.WriteString("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 20\n\n[agents]\n")
	for i := range 10 {
		fmt.Fprintf(&b, "a%d = { kind = \"builder\", repo = \"me/acme\" }\n", i)
	}
	return b.String()
}

// tenRunning is ten agents at their prompts, each held by the launcher.
func tenRunning(t *testing.T) *project {
	t.Helper()
	p := newProject(t, tenAgents())
	idle := map[string]string{}
	for i := range 10 {
		name := fmt.Sprintf("a%d", i)
		p.worktree(t, name)
		p.fake.Hold("acme", name)
		idle[name] = "idle"
	}
	p.session(t, idle)
	return p
}

// eventRound is p's worker run for its first round, a read of the whole
// fleet, and the one event then wakes: what woke it, what the launcher was
// asked in it, and the folders whose git status it read.
func eventRound(t *testing.T, p *project, event func(moves chan<- spec.Moved)) (why string, asked, folders []string) {
	t.Helper()
	return eventRoundAfter(t, p, 10*time.Millisecond, event)
}

// eventRoundAfter is eventRound of a worker whose rounds wait for gap.
func eventRoundAfter(t *testing.T, p *project, gap time.Duration, event func(moves chan<- spec.Moved)) (why string, asked, folders []string) {
	t.Helper()
	swap(t, &watchGap, gap)
	dryRun(t, false)
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	git := &statusCounter{Git: GitRead}
	swap(t, &GitRead, spec.Git(git))
	stream := plantedStream{moves: make(chan spec.Moved)}
	swap(t, &EngineStream, func(string) spec.EngineStream { return stream })
	// the roster's tree is a trigger too: its files are an hour old, and the
	// folders a round makes beside them are there, so nothing but the event
	// wakes a round after the first
	d := envDirs(t)
	for _, dir := range []string{d.State, d.Cache} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := ensurePlugin(d); err != nil {
		t.Fatal(err)
	}
	aged(t, filepath.Dir(p.file), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("LOCALAPPDATA"))
	fl, code := openFleet(d, p.file)
	if fl == nil {
		t.Fatal(code)
	}
	cost := &engine.Rounds{Now: time.Now, CPU: func() (time.Duration, error) { return time.Second, nil }}
	ended := func(n int) bool {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) { //nolint:forbidigo // sleep-polls: a real worker's round, over real files, which signals nothing
			if len(cost.Last()) >= n {
				return true
			}
		}
		return false
	}
	var whole []string
	capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int)
		go func() { done <- watchMeasured(ctx, fl, cost) }()
		if !ended(1) {
			t.Error("the first round did not end")
			return 0
		}
		whole = slices.Clone(p.fake.Calls)
		git.taken()
		event(stream.moves)
		if !ended(2) {
			t.Error("the event was not acted on")
			return 0
		}
		why = cost.Last()[1].Why
		asked = slices.Clone(p.fake.Calls[len(whole):])
		cancel()
		return <-done
	})
	if !slices.Contains(whole, "state a7") {
		t.Fatalf("the first round did not read the whole fleet, so the test counts nothing: %v", whole)
	}
	return why, asked, git.taken()
}

// An event decides for the agent it names: with ten agents running, one
// turn's end planted on the Engine's stream asks the launcher about that
// agent alone, and reads no other's folder.
//
// What it costs when this fails: every turn that ends anywhere in a fleet
// reads the whole fleet, a launcher call an agent, about every 10 s while
// its agents work.
func TestAnEventReadsItsOwnAgentAndNoOther(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	why, asked, folders := eventRound(t, tenRunning(t), func(moves chan<- spec.Moved) {
		moves <- spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "a3", What: spec.SpoolTurnEnd}
	})
	if why != "changed: the session of a3, turn.end" {
		t.Fatalf("the round after ran for %q, not for the event, so the test counts another's reads", why)
	}
	if want := []string{"state a3"}; !slices.Equal(asked, want) {
		t.Errorf("a3's turn ended, and the launcher was asked %v, want %v", asked, want)
	}
	if other := slices.DeleteFunc(folders, func(dir string) bool { return dir == "a3" }); len(other) > 0 {
		t.Errorf("a3's turn ended, and git read the folders of %v", other)
	}
}

// A round woken by one agent acts on no other it has not read: an agent the
// round before read as running, and whose session has ended since with no
// event, is asked for again before the plan that would start another acts.
//
// What it costs when this fails: skein starts, stops or parks an agent on
// what a round read of it minutes ago.
func TestAPlanReadsAnotherAgentBeforeItActsOnIt(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	p := tenRunning(t)
	// a5's process exited, so the whole read plans its restart
	p.fake.Exit("acme", "a5", 1)
	was := wholeRead(t, p)
	// and it runs again by the time a3's event comes
	p.fake.Hold("acme", "a5")
	before := len(p.fake.Calls)
	fl, made, release, ok := planAgents(t.Context(), was, []string{"a3"}, noTurn)
	if !ok {
		t.Fatal("the round read the whole fleet")
	}
	defer release()
	if got, want := p.fake.Calls[before:], []string{"state a3", "state a5"}; !slices.Equal(got, want) {
		t.Errorf("the launcher was asked %v, want %v", got, want)
	}
	if !slices.Equal(fl.of, []string{"a3", "a5"}) {
		t.Errorf("the round says it read %v", fl.of)
	}
	for _, a := range made.Actions {
		if a.Acts() {
			t.Errorf("the plan would %s %s on the round before's word: %s", a.Do, a.Agent, a.Reason)
		}
	}
	if n := fl.World.Fleet.Running; n != 10 {
		t.Errorf("%d agents counted running, want 10: a5 runs again", n)
	}
}

// roomForOne is a roster with room for one agent, and two that want it.
const roomForOne = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 1

[agents]
hub  = { kind = "lead", repo = "me/acme" }
solo = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
`

// wholeRead is p's fleet as a worker's round read it whole.
func wholeRead(t *testing.T, p *project) *crew {
	t.Helper()
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	// a tree read from files changed just now is read again by the next
	// round, which then reads the whole fleet
	aged(t, filepath.Dir(p.file), os.Getenv("XDG_CONFIG_HOME"), os.Getenv("LOCALAPPDATA"))
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	fl.AsRound()
	fl.takeLedger()
	fl.read(t.Context())
	if why := fl.NotWhole(fl.Mark); why != "" {
		t.Fatalf("the first read left something unread: %s", why)
	}
	return fl
}

// noTurn is a turn nobody else holds.
func noTurn() func() { return func() {} }

// An agent's end wakes the start that waited on its room: the round reads
// the agent that ended and the one it then starts.
//
// What it costs when this fails: a start queued on the cap waits for the
// safety round, minutes after its room came free.
func TestAnAgentsEndStartsWhatWaitedOnItsRoom(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	p := newProject(t, roomForOne)
	p.worktree(t, "hub")
	p.worktree(t, "solo")
	p.fake.Hold("acme", "solo")
	was := wholeRead(t, p)
	p.fake.Gone("acme", "solo")
	before := len(p.fake.Calls)
	fl, made, release, ok := planAgents(t.Context(), was, []string{"solo"}, noTurn)
	if !ok {
		t.Fatal("the round read the whole fleet")
	}
	defer release()
	if got, want := p.fake.Calls[before:], []string{"state solo", "list acme", "list acme"}; !slices.Equal(got, want) {
		t.Errorf("the launcher was asked %v, want %v", got, want)
	}
	started := slices.ContainsFunc(made.Actions, func(a plan.Action) bool { return a.Agent == "hub" && a.Starts() })
	if !started || fl.World.Fleet.Running != 0 {
		t.Errorf("hub is not started in the room solo left, %d counted running: %+v", fl.World.Fleet.Running, made.Actions)
	}
}

// The whole fleet is read where the last round can't stand in for the
// agents no event named: there was none, it left something unread, the
// roster moved since, or the name is no agent of the roster's.
//
// What it costs when this fails: a round plans from agents nobody read, or
// from a roster that is no longer the project's.
func TestARoundReadsTheWholeFleetWhereTheLastCantStandInForIt(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	for name, c := range map[string]struct { //nolint:paralleltest // serial, as the test: each case swaps the package's seams
		names []string
		spoil func(t *testing.T, p *project, was *crew)
		of    bool // the round reads only names
	}{
		"nothing amiss":      {names: []string{"hub"}, spoil: func(*testing.T, *project, *crew) {}, of: true},
		"no event names one": {names: nil, spoil: func(*testing.T, *project, *crew) {}},
		"no round before":    {names: []string{"hub"}, spoil: func(_ *testing.T, _ *project, was *crew) { was.ReadAt = time.Time{} }},
		"something unread":   {names: []string{"hub"}, spoil: func(_ *testing.T, _ *project, was *crew) { was.World.NoList = "claude did not answer" }},
		"no agent's name":    {names: []string{"builder-7f"}, spoil: func(*testing.T, *project, *crew) {}},
		"a roster that moved": {names: []string{"hub"}, spoil: func(t *testing.T, p *project, _ *crew) {
			t.Helper()
			if err := os.WriteFile(p.file, []byte(strings.Replace(roomForOne, "cap = 1", "cap = 12", 1)), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newProject(t, roomForOne)
			p.fake.Hold("acme", "hub")
			was := wholeRead(t, p)
			c.spoil(t, p, was)
			held := 0
			_, _, release, ok := planAgents(t.Context(), was, c.names, func() func() { held++; return func() { held-- } })
			if ok {
				release()
			}
			if ok != c.of || held != 0 {
				t.Errorf("the round read %v alone: %v, want %v; turns still held: %d", c.names, ok, c.of, held)
			}
		})
	}
}
