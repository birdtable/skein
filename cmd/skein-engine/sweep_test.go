package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-files/trust/trusttest"

	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// readCount is the wired config reader with each Read counted.
type readCount struct {
	spec.ConfigFiles
	n *atomic.Int64
}

func (r readCount) Read(path string, limit int64) ([]byte, error) {
	r.n.Add(1)
	return r.ConfigFiles.Read(path, limit)
}

func (r readCount) ForOneLoad() spec.ConfigFiles {
	return readCount{r.ConfigFiles.ForOneLoad(), r.n}
}

// A fleet's sweep rule asked for again reads no config file while none
// changes, follows an edit at the next ask, and is an error at the next ask
// once others can write a folder above the roster's.
//
// What it costs when this fails: the Engine of a fleet at rest reads and
// parses each roster again every minute; or it removes a fleet's detail by a
// roster another account could have written.
func TestASweepRuleAskedAgainReadsNoConfig(t *testing.T) { //nolint:paralleltest // serial: it wires the build's config reader
	root := isolate.TempDir(t)
	above := filepath.Join(root, "acme")
	d := paths.Dirs{Home: root, State: filepath.Join(root, "state"), Config: filepath.Join(root, "config")}
	file := filepath.Join(above, "roster", "skein.toml")
	put := func(path, body string, age time.Duration) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		then := time.Now().Add(-age)
		if err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			return os.Chtimes(p, then, then)
		}); err != nil {
			t.Fatal(err)
		}
	}
	const roster = "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\nhub = { kind = \"orchestrator\", repo = \"acme/shop\" }\n\n[record]\nkeep_days = "
	put(filepath.Join(d.Config, "machine.toml"), "[store]\nkeep_days = 40\n", time.Hour)
	put(filepath.Join(filepath.Dir(file), "kinds", "orchestrator.md"), "# Orchestrator\n", time.Hour)
	put(file, roster+"90\n", time.Hour)
	if _, err := registry.Register(d, "acme", file, time.Now()); err != nil {
		t.Fatal(err)
	}
	wired, err := spec.WiredConfigFiles()
	if err != nil {
		t.Fatal(err)
	}
	var reads atomic.Int64
	t.Cleanup(spec.RegisterConfigFiles(readCount{wired, &reads}))
	ruleOf := sweepRule(d)

	first, err := ruleOf("acme")
	if err != nil || first.KeepDays != 90 || reads.Load() == 0 {
		t.Fatalf("the first ask: %+v, %v, after %d reads; want 90 days, read from the files", first, err, reads.Load())
	}
	reads.Store(0)
	if again, err := ruleOf("acme"); err != nil || again != first || reads.Load() != 0 {
		t.Errorf("asked again: %+v, %v, after %d reads; want %+v and no read", again, err, reads.Load(), first)
	}
	put(file, roster+"30\n", time.Hour/2)
	if edited, err := ruleOf("acme"); err != nil || edited.KeepDays != 30 || edited.Config == first.Config {
		t.Errorf("after the edit: %+v, %v; want 30 days, of another version", edited, err)
	}
	trusttest.Loosen(t, above, trusttest.OthersWrite)
	_, err = ruleOf("acme")
	if u := (*machine.Untrusted)(nil); !errors.As(err, &u) {
		t.Errorf("with the folder above the roster's open to others: %v, want it refused", err)
	}
}
