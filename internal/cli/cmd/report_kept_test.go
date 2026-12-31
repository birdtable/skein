package cmd

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
