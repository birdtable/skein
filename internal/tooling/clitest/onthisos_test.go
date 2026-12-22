package clitest

import (
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What it costs when this fails: an acceptance case that joins XDG_CONFIG_HOME
// or XDG_DATA_HOME and "skein" reads a folder skein never wrote to, so on
// Windows the de-newed config and data cases are wrong rather than red. State
// is not asserted here: on Windows skein's state folder is <base>\skein\State,
// which no Join of a variable and "skein" can name, so a case reads it through
// Dirs and no case was de-newed to a state Join.
func TestOnThisOSMakesAConfigOrDataJoinNameSkeinsOwnFolder(t *testing.T) {
	t.Parallel()
	env := OnThisOS(t, map[string]string{
		"XDG_CONFIG_HOME": isolate.TempDir(t), "XDG_STATE_HOME": isolate.TempDir(t), "XDG_DATA_HOME": isolate.TempDir(t),
	})
	d := Dirs(t, env)
	for _, c := range []struct {
		name, xdg, want string
	}{
		{"config", "XDG_CONFIG_HOME", d.Config},
		{"data", "XDG_DATA_HOME", d.Data},
	} {
		if got := filepath.Join(env[c.xdg], names.Tool); got != c.want {
			t.Errorf("%s: Join(%s, %q) = %s, want Dirs's %s", c.name, c.xdg, names.Tool, got, c.want)
		}
	}
}
