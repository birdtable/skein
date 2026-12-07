package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// engine worker is one fleet's rounds as the Engine runs them: without
// --apply, or with a roster by a relative path, it is refused and runs no
// round; with --apply it makes the fleet's round, its lines in its log and
// none on its streams, under the fleet's watch lock, which it lets go when
// it stops.
//
// What it costs when this fails: the Engine's worker for a fleet plans
// without applying, so no agent is started or stopped, or it keeps the
// watch lock after it ends and the next worker for the fleet is refused.
func TestTheEngineWorkerRunsItsFleetsRounds(t *testing.T) { //nolint:paralleltest // serial: the worker takes the process's streams
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	file, err := filepath.Abs(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, true)
	out, code := capture(t, func() int { return EngineWorker(t.Context(), envDirs(t), EngineWorkerOptions{Fleet: file}) })
	if code != ending.Code(ending.Usage) || !strings.Contains(out, "runs with --apply") {
		t.Errorf("a worker without --apply, exit %d:\n%s", code, out)
	}
	dryRun(t, false)
	p.worktree(t, "hub")
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	out, code = capture(t, func() int {
		return EngineWorker(t.Context(), envDirs(t), EngineWorkerOptions{Fleet: filepath.Base(file)})
	})
	if code != ending.Code(ending.Usage) || !strings.Contains(out, "by its full path") {
		t.Errorf("a worker on a relative roster, exit %d:\n%s", code, out)
	}

	log := filepath.Join(isolate.TempDir(t), "state", "watch.log")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	out, _ = capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int, 1)
		go func() { done <- EngineWorker(ctx, envDirs(t), EngineWorkerOptions{Fleet: file, Log: log}) }()
		// its first round planned and applied, hub's start in the ledger,
		// then a stop, as the Engine sends one
		deadline := time.After(time.Minute)
		for b := strings.Join(lines(t), "\n"); !strings.Contains(b, "started hub"); b = strings.Join(lines(t), "\n") {
			select {
			case c := <-done:
				t.Errorf("the worker ended (%d) before hub's start:\n%s", c, b)
				return c
			case <-deadline:
				t.Errorf("no start of hub within a minute:\n%s", b)
				cancel()
				return <-done
			case <-time.After(20 * time.Millisecond):
			}
		}
		cancel()
		return <-done
	})
	if strings.TrimSpace(out) != "" {
		t.Errorf("the worker printed on its streams:\n%s", out)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.Contains(got, "plan acme: 1 to start") || !strings.Contains(got, "the watch stopped") {
		t.Errorf("the worker's log lacks its round or its stop:\n%s", got)
	}
	lockFile, err := projectFile(envDirs(t), "acme", "watch.lock")
	if err != nil {
		t.Fatal(err)
	}
	lock, _, err := plan.LockWatch(t.Context(), lockFile, time.Now())
	if err != nil {
		t.Fatalf("the worker kept acme's watch lock after it stopped: %v", err)
	}
	_ = lock.Release() // the test's own lock, taken to see it was free
}
