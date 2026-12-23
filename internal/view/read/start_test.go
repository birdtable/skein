package read_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// An agent whose own file sets start = "on-demand" reads on demand in the
// view, as plan, up and status hold it down, and a kind's file's summary
// is its responsibility: the view reads the resolved config, never the
// bare roster alone.
//
// What it costs when this fails: the view says an agent waits to be
// started that plan will never start, and shows no responsibility the
// kind wrote down.
func TestTheViewReadsStartAndSummaryFromTheConfigFiles(t *testing.T) {
	dir := t.TempDir()
	if err := readtest.Copy(filepath.Join(readtest.Root(), "tidy"), dir); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"agents/builder.toml": "start = \"on-demand\"\n",
		"kinds/reviewer.toml": "summary = \"Reviews each pull request before it merges.\"\n",
	} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "skein.toml")
	f, err := rostertree.LoadRoster(paths.Dirs{}, file)
	if err != nil {
		t.Fatal(err)
	}
	cfg := readtest.Config(t)
	cfg.Projects = func() ([]projectscope.Project, error) {
		return []projectscope.Project{{Name: "tidy", File: file, Status: projectscope.OK, Formation: f}}, nil
	}
	s, err := read.New(cfg).Snapshot(context.Background(), "tidy", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	a := agents(t, s)
	if got := a["builder"].Desired; got != "on demand" {
		t.Errorf("builder, on demand in its own file, reads %q", got)
	}
	if got := a["reviewer"].Desired; got != "" {
		t.Errorf("reviewer sets no start and reads %q", got)
	}
	if r := a["reviewer"].Responsibility; r == nil || *r != "Reviews each pull request before it merges." {
		t.Errorf("reviewer's kind's summary is not its responsibility: %v", r)
	}
}
