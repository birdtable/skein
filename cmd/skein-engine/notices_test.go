package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	osmachine "github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// noticed is how long a test waits for a move to be told: under the minute
// after which the engine looks on its own, so only a notice can be in time.
const noticed = 20 * time.Second

// A program put in the place of one the engine runs is noticed when it is
// put there, whether its file was replaced in one step or was gone for a
// moment first; one written in place, piece by piece, only once it is whole.
//
// What it costs when this fails: for up to a minute after an upgrade the
// Engine and every fleet's worker run the old build, or the login unit
// starts a program half written.
func TestAReplacedProgramIsNoticedAtOnce(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"in one step", "gone first", "in pieces"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := isolate.TempDir(t)
			path := filepath.Join(dir, "skein")
			for _, p := range []string{path, path + ".new"} {
				if err := os.WriteFile(p, []byte(p), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			r, err := osmachine.Running(path)
			if err != nil {
				t.Fatal(err)
			}
			ctx, end := context.WithCancelCause(t.Context())
			defer end(nil)
			n := watching(ctx, t.Logf, "it is noticed")
			if err := n.Watch(path); err != nil { // watched before it moves, however late the look below starts
				t.Fatal(err)
			}
			go whenReplaced(ctx, n, []osmachine.Started{r}, end)
			running := func(what string, d time.Duration) {
				t.Helper()
				select {
				case <-ctx.Done():
					t.Fatalf("%s ended the engine: %v", what, context.Cause(ctx))
				case <-time.After(d):
				}
			}
			switch name {
			case "in pieces":
				f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				for range 30 { // longer than one quiet spell
					if _, err := f.WriteString("a piece"); err != nil {
						t.Fatal(err)
					}
					running("a program half written", 100*time.Millisecond)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
			case "gone first":
				if err := os.Rename(path, path+".old"); err != nil {
					t.Fatal(err)
				}
				running("a program not there for a moment", 300*time.Millisecond)
				fallthrough
			default:
				if err := os.Rename(path+".new", path); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-ctx.Done():
				if !errors.Is(context.Cause(ctx), spec.ErrEngineReplaced) {
					t.Errorf("ended by %v, want %v", context.Cause(ctx), spec.ErrEngineReplaced)
				}
			case <-time.After(noticed):
				t.Fatalf("not noticed in %s", noticed)
			}
		})
	}
}

// An event a hook keeps unsent is told when it is kept: a fleet's first, in
// the folder made for it, and one of a project the engine was not told of
// whose folder was there. A folder that can't be watched is said once.
//
// What it costs when this fails: an event whose send failed, a session's
// last among them, waits a minute, and its session's rows are not read
// until then.
func TestAnEventKeptUnsentIsToldAtOnce(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	hold := func(project, id string) {
		t.Helper()
		if _, err := unsent.Hold(state, spec.SpoolEvent{Project: project, Session: "s1", ID: id, Kind: "session.end"}); err != nil {
			t.Fatal(err)
		}
	}
	hold("tidy", "a")
	watch := unsentMoved(state, watching(t.Context(), t.Logf, "it is taken in"), t.Logf)
	for _, project := range []string{"acme", "tidy"} {
		moved := watch([]string{"acme"})
		hold(project, "b")
		select {
		case <-moved:
		case <-time.After(noticed):
			t.Fatalf("%s's event was not told in %s", project, noticed)
		}
		for quiet := false; !quiet; { // what the same event still tells
			select {
			case <-moved:
			case <-time.After(200 * time.Millisecond):
				quiet = true
			}
		}
	}

	var said []string
	refused := unsentMoved(state, refusing{}, func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) })
	refused(nil)
	refused(nil)
	if len(said) != 1 {
		t.Errorf("a folder that can't be watched was said %d times, want once: %q", len(said), said)
	}
}

// refusing watches no path.
type refusing struct{ noNotices }

func (refusing) Watch(string) error { return errors.New("no watches left") }

// A file of a fleet's roster that is written is told, and so is one put where
// the roster looked and found none. A path whose folder is not there either
// gives no notice, so the loop looks each poll.
//
// What it costs when this fails: a cap raised in skein.toml, or a kind's file
// added beside it, starts what it queued only at the safety round.
func TestARostersFileThatMovesIsToldAtOnce(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	roster, added := filepath.Join(dir, "skein.toml"), filepath.Join(dir, "machine.md")
	if err := os.WriteFile(roster, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	watch := fileMoves(t.Context())
	for _, p := range []string{roster, added} {
		moved := watch([]string{roster, added})
		if moved == nil {
			t.Fatal("a file that is there gives no notice")
		}
		if err := os.WriteFile(p, []byte("more"), 0o600); err != nil {
			t.Fatal(err)
		}
		select {
		case <-moved:
		case <-time.After(noticed):
			t.Fatalf("%s was not told in %s", filepath.Base(p), noticed)
		}
		for quiet := false; !quiet; { // what the same write still tells
			select {
			case <-moved:
			case <-time.After(200 * time.Millisecond):
				quiet = true
			}
		}
	}
	if watch([]string{filepath.Join(dir, "gone", "kinds", "builder.toml")}) != nil {
		t.Error("a path with no folder is said to be watched")
	}
}
