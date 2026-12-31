package read_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// gitCounted is the fixtures' git, counting each worktree read.
func gitCounted() (func(context.Context, string) (gitread.State, error), func() map[string]int) {
	var mu sync.Mutex
	n := map[string]int{}
	return func(ctx context.Context, dir string) (gitread.State, error) {
			mu.Lock()
			n[dir]++
			mu.Unlock()
			return readtest.Git(ctx, dir)
		}, func() map[string]int {
			mu.Lock()
			defer mu.Unlock()
			out := map[string]int{}
			for k, v := range n {
				out[k] = v
			}
			return out
		}
}

// The home and the capacity plan read no worktree, a stopped agent's
// neither, since a crash is the agent's state and no need (state.NeedFor):
// on a machine that scans every process started, git in every project's
// worktrees was most of /api/v1/projects.
//
// What it costs when this fails: the home takes seconds a worktree, and
// times out on a fleet of twenty.
func TestTheHomeReadsNoWorktree(t *testing.T) {
	cfg := readtest.Config(t)
	git, reads := gitCounted()
	cfg.Git = git
	r := read.New(cfg)
	if _, err := r.Home(bg); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Capacity(bg, "mini"); err != nil {
		t.Fatal(err)
	}
	if n := reads(); len(n) != 0 {
		t.Errorf("with no agent stopped, the home and the plan read %v", n)
	}
	// shop-lead was started and nothing closed it: it stopped
	// unexpectedly, which its box says, and the home reads its worktree
	// no more than any other's
	cfg.Sessions = func(context.Context) claude.Listing { return claude.Listing{} }
	if err := ledger.Append(cfg.Dirs, ledger.Line{Project: "acme", Agent: "shop-lead", Action: ledger.Started, At: readtest.Now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	r = read.New(cfg)
	if _, err := r.Home(bg); err != nil {
		t.Fatal(err)
	}
	if n := reads(); len(n) != 0 {
		t.Errorf("with shop-lead stopped, the home read %v", n)
	}
	// the snapshot reads every agent's, as the panel's Where shows it
	if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if n := reads(); len(n) < 2 {
		t.Errorf("the snapshot read %v", n)
	}
}

// Requests that ask for one worktree while it is read wait for that read:
// one git, however many ask.
func TestOneWorktreeIsReadOnceWhileManyAsk(t *testing.T) {
	cfg := readtest.Config(t)
	var calls atomic.Int32
	release := make(chan struct{})
	cfg.Git = func(ctx context.Context, dir string) (gitread.State, error) {
		calls.Add(1)
		<-release
		return readtest.Git(ctx, dir)
	}
	r := read.New(cfg)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
				t.Error(err)
			}
		}()
	}
	time.Sleep(200 * time.Millisecond)
	close(release)
	wg.Wait()
	// acme's four agents, each read once for the eight snapshots
	if c := calls.Load(); c > 4 {
		t.Errorf("%d git reads for 8 snapshots of 4 worktrees", c)
	}
}

// A stopped agent's trust is asked once while it answers, not on every
// poll: the ask runs git and reads every config home's .claude.json, and was
// most of what was left of /api/v1/projects.
func TestAStoppedAgentsTrustIsAskedOncePerTTL(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Sessions = func(context.Context) claude.Listing { return claude.Listing{} }
	if err := ledger.Append(cfg.Dirs, ledger.Line{Project: "acme", Agent: "shop-lead", Action: ledger.Started, At: readtest.Now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	asked := map[string]int{}
	cfg.Untrusted = func(_ context.Context, dir string) string {
		mu.Lock()
		asked[dir]++
		mu.Unlock()
		return ""
	}
	r := read.New(cfg)
	for range 3 {
		if _, err := r.Home(bg); err != nil {
			t.Fatal(err)
		}
	}
	if asked[readtest.Folder("shop-lead")] != 1 {
		t.Errorf("in three reads of the home, trust was asked %v", asked)
	}
	for dir, n := range asked {
		if n != 1 {
			t.Errorf("%s's trust was asked %d times in three reads of the home", dir, n)
		}
	}
}

// A worktree's status read while its agent ran never answers for that agent
// once it is down: what it committed or changed as it ended is read. The
// status read once it was down answers the polls after it, until it runs again.
//
// What it costs when this fails: a stop says that all is committed and pushed
// from a status seconds older than the agent's last commit (R5).
func TestADownAgentsWorktreeIsReadOnceItIsDown(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := readtest.Config(t)
	cfg.ProcTTL, cfg.GitTTL = 0, time.Hour
	cfg.Shown = readtest.Paned("hub", &spec.ShownPane{Pane: spec.PaneGone, Exit: new(1), Started: readtest.Now.Add(-time.Hour)})
	if err := ledger.Append(cfg.Dirs, ledger.Line{Project: "acme", Agent: "hub", Action: ledger.Started, At: readtest.Now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	var down atomic.Bool
	var unpushed, reads atomic.Int32
	cfg.Procs = func() (proc.Table, error) {
		table := readtest.Table()
		if down.Load() {
			delete(table, 4101) // hub's
		}
		return table, nil
	}
	cfg.Git = func(ctx context.Context, dir string) (gitread.State, error) {
		if dir != readtest.Folder("hub") {
			return readtest.Git(ctx, dir)
		}
		reads.Add(1)
		dirty, n := 0, int(unpushed.Load())
		return gitread.State{Branch: "main", Dirty: &dirty, Unpushed: &n}, nil
	}
	r := read.New(cfg)
	defer r.Close()
	for _, c := range []struct {
		when     string
		down     bool
		unpushed int32 // what git would say now
		want     int
		reads    int32
	}{
		{"it runs", false, 0, 0, 1},
		{"it runs still", false, 1, 0, 1},
		{"it went down with a commit not pushed", true, 1, 1, 2},
		{"it is down still", true, 1, 1, 2},
		{"it runs again", false, 0, 0, 3},
		{"it went down again", true, 2, 2, 4},
	} {
		down.Store(c.down)
		unpushed.Store(c.unpushed)
		s, err := r.Snapshot(bg, "acme", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		hub := agents(t, s)["hub"]
		if runs := hub.Standing() == api.StandingRunning; runs == c.down || hub.Standing() == api.StandingUnread {
			t.Fatalf("%s: hub is %s (%s)", c.when, hub.State, hub.Why)
		}
		if hub.Git == nil || hub.Git.Unpushed == nil {
			t.Fatalf("%s: hub's worktree is unread: %+v", c.when, s.Unread)
		}
		if got := *hub.Git.Unpushed; got != c.want || reads.Load() != c.reads {
			t.Errorf("%s: %d not pushed after %d reads, want %d after %d", c.when, got, reads.Load(), c.want, c.reads)
		}
	}
}
