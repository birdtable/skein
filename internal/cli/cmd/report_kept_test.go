package cmd

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// readsUnder is the wired config reader with each Read of a file under root
// counted.
type readsUnder struct {
	spec.ConfigFiles
	root string
	mu   sync.Mutex
	n    int
}

func (r *readsUnder) Read(path string, limit int64) ([]byte, error) {
	return r.readBy(r.ConfigFiles, path, limit)
}

func (r *readsUnder) readBy(files spec.ConfigFiles, path string, limit int64) ([]byte, error) {
	if strings.HasPrefix(path, r.root) {
		r.mu.Lock()
		r.n++
		r.mu.Unlock()
	}
	return files.Read(path, limit)
}

func (r *readsUnder) ForOneLoad() spec.ConfigFiles {
	return loadUnder{r.ConfigFiles.ForOneLoad(), r}
}

// loadUnder is one load's reader, its reads counted by of.
type loadUnder struct {
	spec.ConfigFiles
	of *readsUnder
}

func (l loadUnder) Read(path string, limit int64) ([]byte, error) {
	return l.of.readBy(l.ConfigFiles, path, limit)
}

func (r *readsUnder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n
}

// A round's lead and idle checks read the roster's config through the kept
// tree: a second round with no file changed reads none of its files again.
//
// What it costs when this fails: every round loads and checks every config
// file and resolves every agent once more for idle_notice_after, the most
// of a round's allocation that grows with the roster.
func TestARoundsIdleChecksReadTheKeptConfig(t *testing.T) { //nolint:paralleltest // serial: it sets the environment and wires the build's config reader
	now := time.Now()
	file := idleLeadFleet(t, now, "idle", "45m")
	roster := filepath.Dir(file)
	then := now.Add(-time.Hour)
	if err := filepath.WalkDir(roster, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, then, then)
	}); err != nil {
		t.Fatal(err)
	}
	wired, err := spec.WiredConfigFiles()
	if err != nil {
		t.Fatal(err)
	}
	r := &readsUnder{ConfigFiles: wired, root: roster}
	t.Cleanup(spec.RegisterConfigFiles(r))
	d := envDirs(t)
	f := rosterAt(d, file)
	if f == nil {
		t.Fatal("the roster does not load")
	}
	var g fleet
	g.assessLeads(d, f, nil, nil, nil, now)
	first := r.count()
	if first == 0 {
		t.Fatal("the first round read no config file, so the count reads nothing")
	}
	g.assessLeads(d, f, nil, nil, nil, now)
	if again := r.count() - first; again != 0 {
		t.Errorf("a second round with nothing changed read %d config files again", again)
	}
}

// A whole round of a quiet fleet reads no file of its roster: its plan, its
// idle checks and its budgets are the kept tree's, judged and not read.
//
// What it costs when this fails: a fleet at rest reads and parses its config
// again each minute, for as long as it runs.
func TestAQuietRoundReadsNoRosterFile(t *testing.T) { //nolint:paralleltest // serial: it sets the environment and wires the build's config reader
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	dryRun(t, false)
	root := filepath.Dir(p.file)
	then := time.Now().Add(-time.Hour)
	if err := filepath.WalkDir(root, func(q string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(q, then, then)
	}); err != nil {
		t.Fatal(err)
	}
	wired, err := spec.WiredConfigFiles()
	if err != nil {
		t.Fatal(err)
	}
	r := &readsUnder{ConfigFiles: wired, root: root}
	t.Cleanup(spec.RegisterConfigFiles(r))
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatalf("the fleet does not open: %d", code)
	}
	round := func() int {
		before := r.count()
		capture(t, func() int {
			ctx, cancel := context.WithCancel(t.Context())
			cancel() // one round
			return watchMeasured(ctx, fl, &engine.Rounds{Now: time.Now, CPU: func() (time.Duration, error) { return time.Second, nil }})
		})
		return r.count() - before
	}
	if round() == 0 {
		t.Fatal("the first round read no roster file, so the count reads nothing")
	}
	for range 3 {
		if n := round(); n != 0 {
			t.Errorf("a round with nothing changed read %d roster files", n)
		}
	}
}
