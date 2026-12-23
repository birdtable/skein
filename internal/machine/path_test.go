package machine

import (
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
)

func TestConfigPathIsInTheConfigFolderOrAnError(t *testing.T) {
	t.Parallel()
	if p, _ := ConfigPath(paths.Dirs{Config: "/cfg/skein"}); p != filepath.FromSlash("/cfg/skein/machine.toml") {
		t.Error(p)
	}
	if p, err := ConfigPath(paths.Dirs{}); err == nil {
		t.Errorf("no config folder named: %q", p)
	}
}
