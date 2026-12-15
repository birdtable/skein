package initfleet

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Make reads and writes nothing; only Apply writes the roster and the run log,
// and a folder that already holds a skein.toml is refused, naming it.
//
// What it costs when this fails: the app's new fleet, which lists the plan
// before it is set up, writes a roster the person had not yet said yes to, or
// over one that was there.
func TestMakeWritesNothingUntilApply(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	p, err := Make(Options{Dir: dir, Project: "acme", Repo: "me/acme", Pin: "v0.4.1", Team: 2})
	if err != nil {
		t.Fatalf("Make: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("Make wrote %d entries", len(entries))
	}
	if err := p.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, f := range []string{p.Toml, filepath.Join(dir, p.Runlog)} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("Apply left no %s: %v", f, err)
		}
	}
	_, err = Make(Options{Dir: dir, Project: "acme", Pin: "v0.4.1"})
	if f, ok := errors.AsType[*Failure](err); !ok || f.Kind != FailExists {
		t.Errorf("Make over a skein.toml: %v, want FailExists", err)
	}
}
