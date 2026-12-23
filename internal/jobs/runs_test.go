package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// kept is a run of heavy-test started at now in d.
func kept(t *testing.T, d paths.Dirs, now time.Time) string {
	t.Helper()
	id, err := NewDetached(d, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := KeepDetached(d, Detached{ID: id, Job: "heavy-test", Command: "npm test", PID: 7, Start: "s", Started: now}); err != nil {
		t.Fatal(err)
	}
	return id
}

func living(is kspec.Tri) kspec.Liveness { return func(int, string) kspec.Tri { return is } }

// A wait reads a run's exit however long after its start it comes, says a run
// still going at the wait's end is running, though its process can't be read,
// and one whose process is gone with no exit is lost; an exit written as the
// process went is the run's.
//
// What it costs when this fails: a gate of 15 minutes has no verdict and is
// run again, or one that died is read as green, or waited on for ever.
func TestAWaitReadsHowADetachedRunEnded(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	synctest.Test(t, func(t *testing.T) {
		id := kept(t, d, time.Now())
		go func() {
			<-time.After(15 * time.Minute)
			if err := EndDetached(d, id, DetachedEnd{Code: 3, Ended: time.Now()}); err != nil {
				t.Error(err)
			}
		}()
		for _, is := range []kspec.Tri{kspec.Yes, kspec.Unread} {
			ctx, stop := context.WithTimeout(t.Context(), 5*time.Minute)
			v, err := Await(ctx, d, id, living(is))
			stop()
			if err != nil || v.State != DetachedRunning || v.Exit != nil {
				t.Errorf("before its end, liveness %v: %+v %v", is, v, err)
			}
		}
		v, err := Await(t.Context(), d, id, living(kspec.Yes))
		if err != nil || v.State != DetachedEnded || v.Exit == nil || *v.Exit != 3 || v.Ended.Sub(v.Started) != 15*time.Minute {
			t.Errorf("ended: %+v %v", v, err)
		}
	})
	now := time.Now()
	if v, err := Await(t.Context(), d, kept(t, d, now), living(kspec.No)); err != nil || v.State != DetachedLost || v.Exit != nil {
		t.Errorf("gone with no exit: %+v %v", v, err)
	}
	last := kept(t, d, now)
	went := func(int, string) kspec.Tri { // the exit lands between the wait's two looks
		if err := EndDetached(d, last, DetachedEnd{Ended: now}); err != nil {
			t.Error(err)
		}
		return kspec.No
	}
	if v, err := Await(t.Context(), d, last, went); err != nil || v.State != DetachedEnded || v.Exit == nil || *v.Exit != 0 {
		t.Errorf("ended as it was looked at: %+v %v", v, err)
	}
}

// An id skein did not make is no run, and never a path.
//
// What it costs when this fails: skein job wait reads or prints a file
// anywhere on the disk.
func TestARunsIDNamesNoPath(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	id := kept(t, d, time.Now())
	for _, bad := range []string{"", "../x", id + "/../" + id, strings.ToLower(id), "20200101T000000Z-00000000"} {
		if _, err := Await(t.Context(), d, bad, living(kspec.No)); !errors.Is(err, ErrNoDetached) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// A run's folder goes a week after the last it wrote, at the next run's
// start: one that ended since, or that still writes its log, is kept.
//
// What it costs when this fails: the state folder keeps every gate's log for
// good, or a long run loses its log while it goes.
func TestADetachedRunIsKeptAWeekPastItsLastWord(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	now := time.Now()
	old := now.Add(-30 * 24 * time.Hour)
	ended, writes := kept(t, d, old), kept(t, d, old)
	log, err := DetachedLog(d, writes)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte("still here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{ended, writes} {
		f, err := detachedFolder(d, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{filepath.Join(f, "run.json"), f} {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	fresh := kept(t, d, now)
	for id, want := range map[string]bool{ended: false, writes: true, fresh: true} {
		if _, _, err := readDetached(d, id); (err == nil) != want {
			t.Errorf("%s: %v, want kept %v", id, err, want)
		}
	}
}

// The tail of a log is its last lines, whole, of a log of any size.
//
// What it costs when this fails: a wait reads a gate's whole log into memory,
// or its verdict comes without the lines that say what was red.
func TestALogsTailIsItsLastLines(t *testing.T) {
	t.Parallel()
	log := filepath.Join(isolate.TempDir(t), "log")
	if got, err := LogTail(log, 2); got != "" || err != nil {
		t.Errorf("no log: %q %v", got, err)
	}
	for text, want := range map[string]string{
		"":               "",
		"a\n":            "a",
		"a\nb\nc\nd\n":   "c\nd",
		"a\nb\nno break": "b\nno break",
		strings.Repeat("a long line of a gate\n", 1<<14) + "red\nexit 1\n": "red\nexit 1",
		"start\n" + strings.Repeat("x", 2*tailBytes) + "\nend\n":           "end",
	} {
		if err := os.WriteFile(log, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := LogTail(log, 2); got != want || err != nil {
			t.Errorf("a log of %d bytes: %q %v, want %q", len(text), got[:min(len(got), 80)], err, want)
		}
	}
}

// The hook reads a wrapper by its --, whatever flags of skein job's own come
// before it, and its deny says how a run outlasts the call.
//
// What it costs when this fails: --detach takes a heavy run past the hook in
// a slot of another job, or an agent never learns of it and its gate is cut.
func TestTheHookReadsADetachedWrapper(t *testing.T) {
	t.Parallel()
	why := func(cmd string) string {
		in := ToolUse{ToolName: "Bash"}
		in.ToolInput.Command = cmd
		out, _ := Decide(pooled(), in, "skein", nil)
		return string(out)
	}
	if r := why("skein job build --detach -- npm run gates"); !strings.Contains(r, "Run it under its own wrapper: skein job heavy-test -- npm run gates") {
		t.Errorf("in another job's slot: %q", r)
	}
	for _, line := range []string{"skein job --detach build -- npm run gates", "skein job --shell --again build --detach -- npm run gates"} {
		if r := why(line); !strings.Contains(r, "Run it under its own wrapper: skein job heavy-test -- npm run gates") {
			t.Errorf("%s: in another job's slot, its flags first: %q", line, r)
		}
	}
	for _, line := range []string{"skein job heavy-test --detach -- npm run gates", "skein job --detach heavy-test -- npm run gates", "skein job --detach -- npm run gates"} {
		if r := why(line); r != "" { // the last names no job, which skein job refuses itself
			t.Errorf("%s: under its own wrapper, or none: %q", line, r)
		}
	}
	if r := why("npm run gates"); !strings.Contains(r, "--detach") || !strings.Contains(r, "skein job wait") {
		t.Errorf("bare: %q", r)
	}
}
