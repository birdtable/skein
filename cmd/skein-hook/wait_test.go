package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/marks"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The wait's stamps move with the agent's wake file and with its stand-down,
// and its first look asks only where a stand-down no session was told of
// waits, or one that can't be read.
//
// What it costs when this fails: with the Engine down an idle agent never
// hears of its note or its stand-down, or every stop starts a whole skein
// to look for nothing.
func TestTheWaitLooksAtTheInboxAndTheStandDown(t *testing.T) {
	t.Parallel()
	d, e := paths.Dirs{State: isolate.TempDir(t)}, hookask.Env{Project: "acme", Agent: "builder-2"}
	first := func(want bool, when string) {
		t.Helper()
		if got := waiting(d.State, e).First; got != want {
			t.Errorf("%s: the first look asks is %v, want %v", when, got, want)
		}
	}
	w := waiting(d.State, e)
	seen := w.Stamps()
	moved := func(what string) {
		t.Helper()
		now := w.Stamps()
		if now == seen {
			t.Errorf("%s moved no stamp: %s", what, now)
		}
		seen = now
	}
	first(false, "with no stand-down")

	wake, err := inbox.Rows{}.Watched(d, e.Project, e.Agent)
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(wake, "a line\n")
	moved("a note")

	r, err := marks.Ask(t.Context(), d, e.Project, e.Agent, marks.Request{Session: "s-1", By: "hub", Asked: time.Unix(1, 0)})
	if err != nil {
		t.Fatal(err)
	}
	moved("a stand-down")
	first(true, "with a stand-down asked")
	if got, _ := marks.Deliver(d, e.Project, e.Agent, r.Session, false); got != marks.Tell {
		t.Fatalf("the stand-down was not told: %v", got)
	}
	first(false, "with the stand-down told")

	asked, err := marks.Path(d, e.Project, e.Agent)
	if err != nil {
		t.Fatal(err)
	}
	write(asked, "{")
	first(true, "with a stand-down that can't be read")
}
