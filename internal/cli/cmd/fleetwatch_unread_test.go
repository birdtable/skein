package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A watch lives through round after round whose session list is unread,
// starting nothing, and starts on the first round that reads it. The binary's
// case holds one such round; this one holds the second, with no 5 s gap.
//
// What it costs when this fails: an unread list is taken for an empty one
// the second time round, and the watch starts a duplicate while it can't see.
func TestTheWatchStartsNothingWhileTheListStaysUnread(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	swap(t, &watchGap, 100*time.Millisecond)
	p := newProject(t, fmt.Sprintf(twoTops, 10))
	p.worktree(t, "hub")
	p.worktree(t, "solo")
	roster, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	mode := filepath.Join(p.claude, "fake-mode")
	if err := os.WriteFile(mode, []byte("fail"), 0o600); err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	count := func(want string) int { return strings.Count(strings.Join(lines(t), "\n"), want) }
	// each rewrite of the roster, unchanged, is a round of its own
	rounds := func(want string, n int) bool {
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for end := time.After(20 * time.Second); count(want) < n; {
			select {
			case <-end:
				return false
			case <-tick.C:
				_ = os.WriteFile(p.file, roster, 0o600)
				_ = os.Chtimes(p.file, time.Now(), time.Now())
			}
		}
		return true
	}
	out, _ := capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int)
		go func() { done <- watchFleet(ctx, fl) }()
		// the third round's line says the second is over
		if !rounds("watch : ", 3) {
			t.Errorf("no third round: %v", lines(t))
		}
		if count("started ") != 0 {
			t.Errorf("a round whose list is unread started an agent: %v", lines(t))
		}
		_ = os.Remove(mode)
		if !rounds("started hub", 1) {
			t.Errorf("hub did not start once the list read: %v", lines(t))
		}
		cancel()
		return <-done
	})
	says(t, "the watch with its list unread", out, "claude's session list is unread")
}
