package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Starts of skein-database that follow one another stop at three, and one more
// may come each ten seconds after them; after a quiet minute three may again.
//
// What it costs when this fails: a skein-database that ends as it starts is
// started in a circle, or one that ended once is never started again.
func TestThreeStartsMayFollowOneAnother(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	l := &startLimit{most: startsAtOnce, every: startEvery}
	for _, step := range []struct {
		after time.Duration
		may   bool
	}{{0, true}, {0, true}, {0, true}, {0, false}, {9 * time.Second, false}, {time.Second, true}, {0, false}, {time.Minute, true}, {0, true}, {0, true}, {0, false}} {
		at = at.Add(step.after)
		if err := l.take(at); (err == nil) != step.may {
			t.Fatalf("a start at %s: %v, want it let: %t", at.Format(time.TimeOnly), err, step.may)
		}
	}
}

// All who find skein-database gone at once wait for one start, and a caller
// that leaves does not end it for the others.
//
// What it costs when this fails: thirty hooks that find it gone start it
// thirty times, or one hook that gives up leaves the rest without a database.
func TestAllWhoFindItGoneWaitForOneStart(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		starts, let := 0, make(chan struct{})
		s := &supervisor{ctx: t.Context(), run: func(ctx context.Context) error {
			starts++
			select {
			case <-let:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}}
		hasty, leave := context.WithCancel(t.Context())
		left, stayed := make(chan error, 1), make(chan error, 2)
		go func() { left <- s.Up(hasty) }()
		synctest.Wait()
		for range 2 {
			go func() { stayed <- s.Up(t.Context()) }()
		}
		synctest.Wait()
		leave()
		if err := <-left; !errors.Is(err, context.Canceled) {
			t.Errorf("the caller that left: %v", err)
		}
		close(let)
		for range 2 {
			if err := <-stayed; err != nil {
				t.Errorf("a caller that stayed: %v", err)
			}
		}
		if starts != 1 {
			t.Errorf("%d starts, want 1", starts)
		}
	})
}

// skein-database is started with the shares machine.toml sets at that start,
// and with the defaults where the file is not there or does not read.
//
// What it costs when this fails: a person's share of the memory never reaches
// the program that opens the databases, or a slip in that file keeps every
// database closed.
func TestSkeinDatabaseIsStartedWithTheSharesOfTheMachineFile(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{Config: isolate.TempDir(t), State: isolate.TempDir(t)}
	bare := databaseArgs(d)
	file, err := d.MachineFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string][]string{
		"[store]\nmemory = \"72M\"\n": append([]string{"-fleet-memory", strconv.Itoa(72 << 20)}, bare...),
		"[store\n":                    bare,
	} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := databaseArgs(d); !slices.Equal(got, want) {
			t.Errorf("with %q it starts with %q, want %q", text, got, want)
		}
	}
}
