package cswap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/environ"
)

// With SKEIN_CSWAP_DIR unset, Dir follows HOME (and XDG_DATA_HOME on Linux),
// so the package's TestMain gives the tests a home of their own and Dir lands
// inside the folder that Isolate made, never in the person's home.
//
// What it costs when this fails: a test reads the machine's real
// claude-swap folder, the accounts and usage of the person running it, and
// its result follows that machine instead of the fixtures.
func TestDirUnsetStaysInTheTestsOwnHome(t *testing.T) {
	testkit.Isolated(t)
	own := filepath.Dir(os.Getenv(appdirs.HomeVar))
	t.Setenv("SKEIN_CSWAP_DIR", "")
	d, err := Dir(environ.Env{})
	if err != nil {
		t.Fatal(err)
	}
	if rel, err := filepath.Rel(own, d); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Errorf("Dir is %s, outside the tests' own folder %s", d, own)
	}
}
