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

// The reader reads the machine file its Config names, never the one in the
// config home of whoever runs the test: an agent's config takes its machine
// level from Config.MachineFile.
//
// What it costs when this fails: a test passes on one host and fails on the
// next whose own machine.toml differs, and the page shows an agent with no model
// where the Home strip reads the machine file fine.
func TestAnAgentsConfigTakesItsMachineLevelFromTheReadersMachineFile(t *testing.T) {
	cfg := readtest.Config(t)
	home := t.TempDir()
	ambient := filepath.Join(home, "skein", "machine.toml")
	if err := os.MkdirAll(filepath.Dir(ambient), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ambient, []byte("cap = 1\n\n[guards]\nno_such_key = 98\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", home)

	dir := t.TempDir()
	for name, body := range map[string]string{
		"skein.toml":         "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\nhome = \"/acme-home\"\n\n[agents]\nbuilder = { kind = \"builder\", repo = \"acme/shop\" }\n",
		"kinds/builder.toml": "model = \"haiku\"\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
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
	s, err := read.New(cfg).Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if b := agents(t, s)["builder"]; b.Model != "haiku" {
		t.Errorf("builder's model reads %q, not its kind's: the config failed on %s, a file the reader was not given", b.Model, ambient)
	}
}
