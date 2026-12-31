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

// A roster of one-line agents sets model, effort and context in
// each kind's file, not on the agent's line. The view reads them with
// every level applied, as the start and status do.
//
// What it costs when this fails: the second live trial's acme page said
// "Close to compaction: hub Infinity% · shop-lead Infinity%" and "2 agents
// at 80% context or more": every limit read 0 from the agent's line, and
// the page divided by it.
func TestTheViewReadsAKindsModelAndContext(t *testing.T) {
	cfg := readtest.Config(t)
	dir := t.TempDir()
	files := map[string]string{
		"skein.toml": "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\nhome = \"/acme-home\"\n\n[agents]\n" +
			"builder = { kind = \"builder\", repo = \"acme/shop\" }\nhub = { kind = \"hub\", repo = \"acme/hq\" }\n",
		"kinds/builder.toml": "model = \"haiku\"\neffort = \"low\"\ncontext = 120_000\n",
		"kinds/hub.toml":     "model = \"sonnet\"\ncontext = 100_000\n",
		"agents/hub.toml":    "model = \"opus\"\n",
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "skein.toml")
	f, err := rostertree.LoadRoster(paths.Dirs{}, file)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Projects = func() ([]projectscope.Project, error) {
		return []projectscope.Project{{Name: "acme", File: file, Status: projectscope.OK, Formation: f}}, nil
	}
	cfg.Shown = nil // the limits are this roster's, not the made-up rows'
	s, err := read.New(cfg).Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	a := agents(t, s)
	b, hub := a["builder"], a["hub"]
	if b.Model != "haiku" || b.Effort != "low" || b.Context == nil || b.Context.Limit != 120_000 {
		t.Errorf("builder: model %q effort %q context %+v", b.Model, b.Effort, b.Context)
	}
	if hub.Model != "opus" || hub.Context == nil || hub.Context.Limit != 100_000 {
		t.Errorf("hub, whose own file sets its model: model %q context %+v", hub.Model, hub.Context)
	}
}
