package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// clockFile is hatch's control file, made as hatch makes it, and the getenv
// that names it.
func clockFile(t *testing.T) (string, func(string) string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clock")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, func(k string) string {
		if k == budgetClock {
			return path
		}
		return ""
	}
}

func clockSaid(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A wait for a slot pauses hatch's hang clock, "wait <who>" when it
// begins, <who> the holder it waits behind, and "go" once it has the slot,
// before the command runs; a wait that ends without the slot says "go"
// too. A slot taken at once, or no HATCH_BUDGET_CLOCK, writes nothing, and
// skein never makes the file.
//
// What it costs when this fails: hatch's hang guard counts a tier queued
// for the heavy-test slot as hung and fails it, or a clock left paused
// never catches a real hang.
func TestASlotWaitPausesHatchsClock(t *testing.T) { //nolint:paralleltest // serial: its subtests run in order in the one-slot folder, dir
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		path, getenv := clockFile(t)
		first, err := AcquireClocked(context.Background(), spec(dir, 1, "builder", 0), getenv, roomy, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := clockSaid(t, path); got != "" {
			t.Fatalf("a slot taken at once wrote %q", got)
		}
		got := make(chan error, 1)
		go func() {
			h, err := AcquireClocked(context.Background(), spec(dir, 1, "builder-2", 0), getenv, roomy, nil, nil)
			if err == nil && clockSaid(t, path) != "wait acme/builder\ngo\n" { // "go" lands before the command runs
				err = os.ErrInvalid
			}
			_ = h.Release()
			got <- err
		}()
		synctest.Wait() // the waiter has written its wait and blocks on the slot
		if err := first.Release(); err != nil {
			t.Fatal(err)
		}
		if err := <-got; err != nil {
			t.Fatalf("the waiter: %v, the clock said %q", err, clockSaid(t, path))
		}
		if said := clockSaid(t, path); said != "wait acme/builder\ngo\n" {
			t.Fatalf("a wait that got its slot: %q", said)
		}
	})

	t.Run("a wait given up on resumes the clock", func(t *testing.T) { //nolint:paralleltest // serial: shares the parent's one-slot folder, dir
		path, getenv := clockFile(t)
		held, err := Acquire(context.Background(), spec(dir, 1, "builder", 0))
		if err != nil {
			t.Fatal(err)
		}
		defer held.Release()
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if _, err := AcquireClocked(ctx, spec(dir, 1, "builder-2", 0), getenv, roomy, nil, nil); err == nil {
			t.Fatal("a held slot was had")
		}
		if said := clockSaid(t, path); said != "wait acme/builder\ngo\n" {
			t.Fatalf("a wait given up on: %q", said)
		}
	})

	t.Run("unset or missing, nothing is written or made", func(t *testing.T) { //nolint:paralleltest // serial: shares the parent's one-slot folder, dir
		missing := filepath.Join(t.TempDir(), "none")
		held, err := Acquire(context.Background(), spec(dir, 1, "builder", 0))
		if err != nil {
			t.Fatal(err)
		}
		defer held.Release()
		for _, env := range []func(string) string{
			func(string) string { return "" },
			func(string) string { return missing },
		} {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
			_, _ = AcquireClocked(ctx, spec(dir, 1, "builder-2", 0), env, roomy, nil, nil)
			cancel()
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Fatalf("skein made hatch's file: %v", err)
		}
	})
}

// roomy is a disk above its floor.
func roomy() string { return "" }

// A run waits while the disk is below the floor, saying so once and pausing
// hatch's clock, and takes its slot when there is room again.
//
// What it costs when this fails: heavy runs start on a full disk.
func TestAJobWaitsBelowTheDiskFloor(t *testing.T) { //nolint:paralleltest // serial: synctest's own bubble
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		path, getenv := clockFile(t)
		reads := 0
		below := func() string {
			reads++
			if reads == 2 { // the wait has begun: the watch can see whose it is
				st, err := Read(filepath.Join(filepath.Dir(dir), DiskQueue), DiskPlaces)
				if err != nil || len(st.Holders) != 1 || st.Holders[0].Agent != "builder" {
					t.Errorf("during the wait %s holds %v %v", DiskQueue, st.Holders, err)
				}
			}
			return short(int64(reads), 3, "/vol", "3B")
		}
		var told []string
		h, err := AcquireClocked(context.Background(), spec(dir, 1, "builder", 0), getenv, below, nil, func(s string) { told = append(told, s) })
		if st, rerr := Read(filepath.Join(filepath.Dir(dir), DiskQueue), DiskPlaces); rerr != nil || len(st.Holders) != 0 {
			t.Errorf("a place in %s kept after the wait: %v %v", DiskQueue, st.Holders, rerr)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = h.Release() }()
		if reads != 4 { // two short, one with room, one once the slot is held
			t.Errorf("read the disk %d times", reads)
		}
		if len(told) != 1 || !strings.HasPrefix(told[0], "disk below floor: ") {
			t.Errorf("told %q", told)
		}
		if said := clockSaid(t, path); said != "wait disk\ngo\n" {
			t.Errorf("the clock: %q", said)
		}
	})
}
