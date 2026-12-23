package lifecycle

import (
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A roster's [record] anchor is part of each agent's configuration version:
// setting it, and naming another place in it, each give another id.
//
// What it costs when this fails: where a fleet's chain is anchored changes,
// and its agents still read as configured the same.
func TestTheRostersAnchorMovesTheConfigVersion(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	version := func(record string) string {
		t.Helper()
		tree, err := rostertree.Load(rostertree.Paths{
			Roster:  filepath.Join(dir, "skein.toml"),
			Machine: filepath.Join(dir, "machine.toml"),
			Source:  []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n" + record + "[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\n"),
		})
		if err != nil {
			t.Fatal(err)
		}
		e, err := tree.Resolve("e2e")
		if err != nil {
			t.Fatal(err)
		}
		in, err := VersionInputs(e, roster.Runtime{Name: "claude"})
		if err != nil {
			t.Fatal(err)
		}
		return roster.VersionID(in)
	}
	unset := version("")
	one := version("[record]\nanchor = { to = '" + filepath.Join(dir, "receipts") + "' }\n") // a full path on every system, in quotes that keep a \ as it is
	other := version("[record]\nanchor = { to = \"https://tsa.example.com/stamp\" }\n")
	if one == unset || other == unset || one == other {
		t.Errorf("version ids: unset %s, a folder %s, a service %s; want three", unset, one, other)
	}
}
