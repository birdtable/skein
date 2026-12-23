package roster_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// smallRoster is a skein.toml of three agents and nothing set: a hub and two
// builders under it.
const smallRoster = `fleet    = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 4

[agents]
hub       = { kind = "orchestrator", repo = "acme/hq" }
builder-2 = { kind = "builder", reports_to = "hub", repo = "acme/shop" }
builder-3 = { kind = "builder", reports_to = "hub", repo = "acme/shop" }
`

// tree is the tree config's reader makes of files: a machine.* file is this
// machine's, and every other the roster repo's.
func tree(t *testing.T, files map[string]string) (*roster.Tree, error) {
	t.Helper()
	root := isolate.TempDir(t)
	at := func(name string) string {
		if strings.HasPrefix(name, "machine.") {
			return filepath.Join(root, "xdg", name)
		}
		return filepath.Join(root, "repo", name)
	}
	for name, body := range files {
		writeTo(t, at(name), body)
	}
	return rostertree.Load(rostertree.Paths{Roster: at("skein.toml"), Machine: at("machine.toml")})
}

func mustTree(t *testing.T, files map[string]string) *roster.Tree {
	t.Helper()
	tr, err := tree(t, files)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func resolve(t *testing.T, tr *roster.Tree, name string) roster.Effective {
	t.Helper()
	e, err := tr.Resolve(name)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
