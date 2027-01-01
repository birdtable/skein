package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// storedShown is an Engine that keeps the unsaved work it is sent.
type storedShown struct{ keptShown }

func (s *storedShown) ShowAgents(ctx context.Context, project string, shown []spec.AgentShown) error {
	for _, a := range shown {
		if a.Work != nil {
			s.rows = append(slices.DeleteFunc(s.rows, func(r spec.AgentShown) bool { return r.Agent == a.Agent }), spec.AgentShown{Agent: a.Agent, Work: a.Work})
		}
	}
	return s.keptShown.ShowAgents(ctx, project, shown)
}

// cleanFolder is what git says of a folder with nothing unsaved.
func cleanFolder() spec.Worktree {
	dirty, unpushed := 0, 0
	return spec.Worktree{Dirty: &dirty, Unpushed: &unpushed}
}

// gitFolder makes dir a folder on a branch of its own, last written at.
func gitFolder(t *testing.T, dir string, at time.Time) {
	t.Helper()
	dot := filepath.Join(dir, ".git")
	if err := os.MkdirAll(dot, 0o700); err != nil {
		t.Fatal(err)
	}
	head, index := filepath.Join(dot, "HEAD"), filepath.Join(dot, "index")
	if err := errors.Join(os.WriteFile(head, []byte("ref: refs/heads/"+filepath.Base(dir)+"\n"), 0o600), os.WriteFile(index, []byte("DIRC"), 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{head, index, dot, dir} {
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

// With 86 agents down, a round reads 8 of their folders until each was read
// once, and then none, with no git started for it, however long they stay down. A
// Command the Engine applies beside the rounds reads 8 at most, and none once
// the rounds have: it takes their rows. Each folder read is about seven git programs (B-752).
//
// What it costs when this fails: every Command reads all 86 again, 567 git
// programs each, or a quiet fleet's rounds go on reading them on a clock.
func TestSettledDownFoldersAreNotReadAgain(t *testing.T) { //nolint:paralleltest // it swaps the package's seams
	const down = 86
	p := newProject(t, heldFleet(down))
	engine := &storedShown{}
	swap(t, &EngineShown, func(string) spec.ShownAgents { return engine })
	now := time.Now()
	swap(t, &fleetNow, func() time.Time { return now })
	// Whether a folder is trusted is asked each round of an agent whose start
	// has no end on the ledger, a git program each: not the reading counted here.
	swap(t, &untrusted, func(context.Context, paths.Dirs, string) string { return "" })
	for i := range down {
		gitFolder(t, filepath.Join(p.home, "agents", "builder-"+strconv.Itoa(i)), now.Add(-time.Hour))
		if err := ledger.Append(envDirs(t), ledger.Line{At: now.Add(-3 * time.Hour), Project: "acme", Agent: "builder-" + strconv.Itoa(i), Action: ledger.Started, Reason: "declared, not running"}); err != nil {
			t.Fatal(err)
		}
	}
	reads := 0
	swap(t, &gitRead, func(context.Context, string) (spec.Worktree, error) {
		reads++
		return cleanFolder(), nil
	})
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	fl.AsRound()
	fl.roundLines()
	ctx := t.Context()
	bg := beside.New(ctx, fl.Dirs, fl.Roster.Project, fl.Now, func(string, ...any) {})
	defer bg.Wait()
	round := func() {
		var pl plan.Plan
		var release func()
		fl, pl, code, release = planRound(ctx, fl, func() func() { release, _ := loop.Turn(ctx, fl.Roster.Project); return release })
		if code != 0 {
			t.Fatalf("plan: %d", code)
		}
		plan.Apply(ctx, pl, fl.Agents, fl.World.Observed, hosted(Engine.Host, fl, fl.deps(ctx, nil)))
		endRound(ctx, release, fl, map[string]int{}, pl.OnDiskFloor(), bg)
		bg.Wait()
	}
	served := func() {
		c, code := openFleetIn(ctx, envDirs(t), p.file)
		if c == nil {
			t.Fatal(code)
		}
		c.read(context.WithValue(ctx, actingKey{}, &acting{agent: "builder-3", project: "acme"}))
	}
	want := func(what string, n int, do func()) (gits int64) {
		t.Helper()
		reads = 0
		was := runcost.Read(nil)
		do()
		if reads != n {
			t.Errorf("%s read %d down folders, want %d", what, reads, n)
		}
		for name, n := range runcost.Read(nil).Since(was).Starts {
			if strings.HasPrefix(name, "git ") {
				gits += n
			}
		}
		return gits
	}
	capture(t, func() int {
		want("a Command before any round", workAnew, served)
		for left := down; left > 0; left -= workAnew {
			want("a round with folders to read", min(workAnew, left), round)
			now = now.Add(30 * time.Second)
		}
		for _, later := range []time.Duration{0, 6 * time.Minute, time.Hour} {
			now = now.Add(later)
			if n := want("a settled round "+later.String()+" on", 0, round); n != 0 {
				t.Errorf("a settled round %s on started %d git programs, want 0", later, n)
			}
		}
		if n := want("a Command beside it", 0, served); n != 0 {
			t.Errorf("a Command started %d git programs, want 0", n)
		}
		fl.turns.heard(turn("builder-3", spec.SpoolTurnStart), time.Now())
		want("the round after one crashed in mid turn", 1, round)
		return 0
	})
}

// The live work of an agent that went down is what its folder held after its
// last turn: read again after a crash in mid turn, whose row is a turn old,
// and acted on in the round that read it, before the row is sent. An agent
// whose folder waits for a later round has none until then, whatever its row
// says. A folder git can't read is tried three times. A command outside the
// rounds goes by the rows they left, and reads the folders itself with no Engine.
//
// What it costs when this fails: an agent that crashed in mid turn stays down
// with its work unsaved, or is started again for work it pushed long ago.
func TestADownAgentsWorkIsWhatItsLastTurnLeft(t *testing.T) { //nolint:paralleltest // it swaps the package's seams
	p := newProject(t, heldFleet(10))
	one, none := 1, 0
	old := &spec.ShownWork{Dirty: &one, Unpushed: &none, Why: "an earlier turn's"}
	engine := &storedShown{}
	engine.rows = []spec.AgentShown{{Agent: "builder-0"}, {Agent: "builder-1", Work: old}, {Agent: "builder-9", Work: old}}
	swap(t, &EngineShown, func(string) spec.ShownAgents { return engine })
	folders, reads := map[string]spec.Worktree{}, map[string]int{}
	swap(t, &gitRead, func(_ context.Context, dir string) (spec.Worktree, error) {
		name := filepath.Base(dir)
		reads[name]++
		if name == "builder-2" {
			return spec.Worktree{}, errors.New("git status: timed out")
		}
		if w, ok := folders[name]; ok {
			return w, nil
		}
		return cleanFolder(), nil
	})
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	down := downSince(t, fl, 10, time.Now().Add(-time.Hour))
	holds := func(what string, want ...string) {
		t.Helper()
		var got []string
		for name, w := range fl.downWork(t.Context(), down) {
			if w.Dirty != nil && *w.Dirty > 0 || w.Unpushed != nil && *w.Unpushed > 0 {
				got = append(got, name)
			}
		}
		if slices.Sort(got); !slices.Equal(got, want) {
			t.Errorf("%s: live work of %v, want of %v", what, got, want)
		}
	}
	ends := func() {
		t.Helper()
		if err := fl.turns.show(t.Context(), nil, nil, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	fl.AsRound()
	folders["builder-0"] = spec.Worktree{Dirty: &one, Unpushed: &none}
	holds("the first round, builder-1 clean by now and builder-9 not read yet", "builder-0")
	holds("the same round, planned again", "builder-0")
	ends()
	folders["builder-9"] = spec.Worktree{Dirty: &none, Unpushed: &one}
	holds("the second round", "builder-0", "builder-9")
	ends()

	fl.turns.heard(turn("builder-3", spec.SpoolTurnStart), time.Now())
	folders["builder-3"] = spec.Worktree{Dirty: &one, Unpushed: &none}
	holds("builder-3 crashed in mid turn", "builder-0", "builder-3", "builder-9")
	ends()
	holds("the round after", "builder-0", "builder-3", "builder-9")
	ends()
	if reads["builder-0"] != 1 || reads["builder-3"] != 2 || reads["builder-2"] != downReads {
		t.Errorf("read builder-0 %d times, builder-3 %d and builder-2 %d, want 1, 2 and %d", reads["builder-0"], reads["builder-3"], reads["builder-2"], downReads)
	}

	fl.Watching = false
	clear(reads)
	holds("a command, from the rows the rounds left", "builder-0", "builder-3", "builder-9")
	if len(reads) != 0 {
		t.Errorf("a command read the folders %v, want none", reads)
	}
}

// downSince is the fleet's builders, want of them, down since a run begun at.
func downSince(t *testing.T, fl *crew, want int, at time.Time) []loop.Down {
	t.Helper()
	var down []loop.Down
	for _, a := range fl.Roster.Agents {
		if strings.HasPrefix(a.Name, "builder-") {
			down = append(down, loop.Down{Name: a.Name, OnDemand: true, RanAt: at})
		}
	}
	if len(down) != want {
		t.Fatalf("%d agents down, want %d", len(down), want)
	}
	return down
}

// A command reads the folder of each down agent whose row was told nothing
// since its last run, 8 at most, whether its row is older or missing, or no
// Engine answers. Of nine, the plan names the one not read, and it is another
// one in another minute.
//
// What it costs when this fails: skein fleet start leaves an agent down that
// went down holding work, or leaves the same one unread every time.
func TestACommandReadsTheFoldersNoRoundHasRead(t *testing.T) { //nolint:paralleltest // it swaps the package's seams
	p := newProject(t, heldFleet(9))
	now := time.Now().Truncate(time.Minute)
	swap(t, &fleetNow, func() time.Time { return now })
	swap(t, &untrusted, func(context.Context, paths.Dirs, string) string { return "" })
	ran, one, none := now.Add(-3*time.Hour), 1, 0
	for i := range 9 {
		if err := ledger.Append(envDirs(t), ledger.Line{At: ran, Project: "acme", Agent: "builder-" + strconv.Itoa(i), Action: ledger.Started, Reason: "declared, not running"}); err != nil {
			t.Fatal(err)
		}
	}
	engine := &storedShown{}
	reads := map[string]int{}
	swap(t, &gitRead, func(_ context.Context, dir string) (spec.Worktree, error) {
		reads[filepath.Base(dir)]++
		return spec.Worktree{Dirty: &one, Unpushed: &none}, nil
	})
	dryRun(t, true)
	// planned is the agents a command's plan names as unread, by name.
	planned := func() (unread []string) {
		t.Helper()
		clear(reads)
		fl, code := openFleet(envDirs(t), p.file)
		if fl == nil {
			t.Fatal(code)
		}
		capture(t, func() int { fl.read(t.Context()); return 0 })
		for name, o := range fl.World.Observed {
			switch {
			case o.LiveUnread != "" && o.Live != "" || o.LiveUnread != "" && reads[name] > 0:
				t.Errorf("%s was read, and is said to be unread: %q", name, o.LiveUnread)
			case o.LiveUnread != "":
				unread = append(unread, name)
			case strings.HasPrefix(name, "builder-") && o.Live == "":
				t.Errorf("%s holds work and the command found none, and did not say it is unread", name)
			}
		}
		return unread
	}
	for what, shown := range map[string]func(string) spec.ShownAgents{
		"no row":    func(string) spec.ShownAgents { return engine },
		"no Engine": nil,
	} {
		swap(t, &EngineShown, shown)
		left := map[string]bool{}
		for range 60 {
			unread := planned()
			if len(unread) != 1 || len(reads) != workAnew {
				t.Fatalf("%s: a command read %d folders and named %v as unread, want %d and one", what, len(reads), unread, workAnew)
			}
			left[unread[0]] = true
			now = now.Add(time.Minute)
		}
		if len(left) < 2 {
			t.Errorf("%s: every command left %v unread", what, left)
		}
	}

	// A row told in an earlier run is read over; one told since is taken.
	swap(t, &EngineShown, func(string) spec.ShownAgents { return engine })
	for i := range 9 {
		at := ran.Add(time.Minute)
		if i == 4 {
			at = ran.Add(-time.Minute)
		}
		engine.rows = append(engine.rows, spec.AgentShown{Agent: "builder-" + strconv.Itoa(i), Work: &spec.ShownWork{Dirty: &one, Unpushed: &none, Why: "1 file is changed", At: at}})
	}
	if unread := planned(); len(unread) != 0 || len(reads) != 1 || reads["builder-4"] != 1 {
		t.Errorf("a command read %v and named %v as unread, want builder-4 read alone", reads, unread)
	}
}
