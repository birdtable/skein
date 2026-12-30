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
		VarConfig: isolate.TempDir(t), VarState: isolate.TempDir(t), VarData: isolate.TempDir(t),
	})
	d := Dirs(t, env)
	for _, c := range []struct {
		name, key, want string
	}{
		{"config", VarConfig, d.Config},
		{"data", VarData, d.Data},
	} {
		if got := filepath.Join(env[c.key], names.Tool); got != c.want {
			t.Errorf("%s: Join(%s, %q) = %s, want Dirs's %s", c.name, c.key, names.Tool, got, c.want)
		}
	}
}
