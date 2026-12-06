package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// #3527: a watch given --log writes its lines to that day log, its rounds
// and the line it stops on, and prints none of them on its own streams,
// which the login service keeps as its crash file; the streams are its
// own again once it stops. Without the log taken (fleetwatch.go's WatchLog),
// the lines are on the streams and the log is empty, and this is red.
//
// What it costs when this fails: watch.log has two writers, launchd's
// redirect and the day log, or the watch's lines land in the crash file
// and never rotate.
func TestAWatchWithALogWritesItsLinesThereAndNotOnItsStreams(t *testing.T) { //nolint:paralleltest // serial: the watch takes the process's streams
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	dryRun(t, false)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	log := filepath.Join(t.TempDir(), "state", "watch.log")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	fl.watchLog = log
	restored := true
	out, _ := capture(t, func() int {
		// a watch runs its first round whatever its context, then stops on it
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		streams := os.Stdout //nolint:forbidigo // the process's stream, which the watch must put back
		c := watchFleet(ctx, fl)
		restored = os.Stdout == streams //nolint:forbidigo // as above
		return c
	})
	if strings.TrimSpace(out) != "" {
		t.Errorf("the watch printed on its streams:\n%s", out)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.Contains(got, "the watch started") || !strings.Contains(got, "plan acme") || !strings.Contains(got, "the watch stopped") {
		t.Errorf("watch.log lacks the round or the stop line:\n%s", got)
	}
	if !restored {
		t.Error("the watch left os.Stdout on its log")
	}
}

// #3527: --log names the watch's log, so up refuses it without --watch,
// and up --watch refuses it where the login service would run the watch,
// which names its own.
func TestUpRefusesALogWithoutAWatchOfItsOwn(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's streams
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file, Log: "/tmp/watch.log"}) })
	if code != ending.Code(ending.Usage) || !strings.Contains(out, "--log is the watch's log: it goes with --watch") {
		t.Errorf("up --log, exit %d:\n%s", code, out)
	}
	if got := watchFlag(PlanOptions{Log: "/tmp/watch.log"}); got != "--log" {
		t.Errorf("the login service's watch carries --log: %q", got)
	}
}
