package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// A stand-down an agent's hook has not read is said in one set of
// words, plan.UnreadWords, by status, send, doctor and the view: its age,
// and how standdown_unread_after lets a park close it. A request 3m old
// waits for the limit, and one 15m old is past it.
//
// What it costs when this fails: status says the request went unread while
// send, doctor and the page say nothing of it, or each says it its own way,
// and a person reading one of them does not learn the park that ends it.
func TestAStandDownUnreadReadsTheSameEverywhere(t *testing.T) {
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
	}
	p.session(t, map[string]string{"builder": "idle"})
	noGates(t)
	f, err := formation.Load(envDirs(t), p.file)
	if err != nil {
		t.Fatal(err)
	}
	// the view reads readtest's machine, whose shop-lead the hook events
	// leave idle at its prompt; it takes a state folder of its own, and
	// status, send and doctor read the same one after it
	cfg := readtest.Config(t)
	cfg.Dirs.State = filepath.Join(os.Getenv("XDG_STATE_HOME"), "skein")
	hx, _ := sharedHooks(t, cfg.Dirs.State)
	cfg.LastHooks = rowsOf(hx)
	path, err := stoppedFile(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	vf, err := formation.Load(envDirs(t), filepath.Join(readtest.Root(), "acme", "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	const viewAgent = "shop-lead"

	for _, ago := range []time.Duration{3 * time.Minute, 15 * time.Minute} {
		now := time.Now()
		if err := plan.HoldAsleep(path, "builder", "operator", now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
		want := plan.UnreadWords(f, "builder", now.Add(-ago), time.Now())
		if !strings.Contains(want, ago.String()) || !strings.Contains(want, "standdown_unread_after") || !strings.Contains(want, "park builder --apply") {
			t.Fatalf("%s: the words name no age, key or park: %s", ago, want)
		}

		cliSays(t, p.file, ago, want)
		if err := plan.HoldAsleep(path, viewAgent, "operator", readtest.Now.Add(-ago)); err != nil {
			t.Fatal(err)
		}
		viewSaysWords(t, cfg, viewAgent, ago, plan.UnreadWords(vf, viewAgent, readtest.Now.Add(-ago), readtest.Now))
	}
}

// cliSays fails t where status, a dry send to builder or doctor's warnings
// do not say want.
func cliSays(t *testing.T, file string, ago time.Duration, want string) {
	t.Helper()
	out, _ := capture(t, func() int { return Status(envDirs(t), StatusOptions{File: file}) })
	if !strings.Contains(out, want) {
		t.Errorf("%s: status does not say %q:\n%s", ago, want, out)
	}
	dryRun(t, true)
	out, _ = capture(t, func() int { return Send(SendOptions{File: file, Name: "builder", Text: "review PR 41"}) })
	dryRun(t, false)
	if !strings.Contains(out, want) {
		t.Errorf("%s: send does not say %q:\n%s", ago, want, out)
	}
	if w := inboundHeld(context.Background(), envDirs(t), file); !contains(w, "builder: "+want) {
		t.Errorf("%s: doctor does not warn %q: %q", ago, want, w)
	}
}

// viewSaysWords fails t where the view's snapshot of acme does not read
// name idle with want as its why.
func viewSaysWords(t *testing.T, cfg read.Config, name string, ago time.Duration, want string) {
	t.Helper()
	s, err := read.New(cfg).Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range s.Agents {
		if a.Name == name {
			if a.State != string(contract.Idle) || a.Why != want {
				t.Errorf("%s: the view says %s %q, want idle %q", ago, a.State, a.Why, want)
			}
			return
		}
	}
	t.Fatalf("the view read no %s", name)
}

// contains is whether lines holds line.
func contains(lines []string, line string) bool {
	for _, l := range lines {
		if l == line {
			return true
		}
	}
	return false
}
