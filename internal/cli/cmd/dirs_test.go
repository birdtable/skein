package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// testDirs is skein's folders from the test's environment at the moment a
// command starts, as cmd/skein's readDirs reads the binary's: a test that
// sets HOME or an XDG variable moves them.
func testDirs() (paths.Dirs, error) { return dirs.ReadHere(os.Getenv) }

// envDirs is testDirs for a test, which fails where they can't be read.
func envDirs(t testing.TB) paths.Dirs {
	t.Helper()
	d, err := testDirs()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// isolatedDirs gives a serial test an environment and folders of its own,
// and keeps the stand-ins TestMain named. It clears every other variable, so
// a test calls it before it sets any.
func isolatedDirs(t testing.TB) paths.Dirs {
	t.Helper()
	restore, err := testkit.Isolate(testkit.Keep("SKEIN_CLAUDE", "SKEIN_CSWAP_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := restore(); err != nil {
			t.Error(err)
		}
	})
	return envDirs(t)
}

// ownDirs is skein's folders under a home of the test's own, read as the
// binary reads its own (dirs.ReadHere) from variables handed in, never set
// on the process: tests that call it run side by side, each with its
// own folders. A command that reaches ReadDirs reads the process's, not these.
func ownDirs(t testing.TB) paths.Dirs {
	t.Helper()
	home := isolate.TempDir(t)
	env := map[string]string{
		"HOME":            home,
		"USERPROFILE":     home, // the home where a system names it so
		"LOCALAPPDATA":    filepath.Join(home, "AppData", "Local"),
		"XDG_CONFIG_HOME": home + "/.config",
		"XDG_STATE_HOME":  home + "/.local/state",
		"XDG_DATA_HOME":   home + "/.local/share",
		"XDG_CACHE_HOME":  home + "/.cache",
	}
	d, err := dirs.ReadHere(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	return d
}
